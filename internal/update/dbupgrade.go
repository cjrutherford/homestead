package update

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
	"homestead/internal/backup"
	"homestead/internal/catalog"
	"homestead/internal/operation"
)

// Seams and bounds of the database major upgrade (ADR-070); variables so
// tests stub the docker calls and shorten the waits.
var (
	// execStdin runs a command in a running container with stdin supplied
	// by the caller, returning stdout. Secrets travel on stdin only, the
	// way backup.execContainer sends them.
	execStdin = func(ctx context.Context, container string, stdin io.Reader, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "docker", append([]string{"exec", "-i", container}, args...)...)
		cmd.Stdin = stdin
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("exec %s: %w: %s", container, err, strings.TrimSpace(stderr.String()))
		}
		return stdout.String(), nil
	}
	// exportDatabase writes the plain-SQL dump (the backup exporter).
	exportDatabase = backup.ExportDatabase
	// freeBytes reports free space on the filesystem holding path.
	freeBytes = func(path string) (int64, error) {
		var st syscall.Statfs_t
		if err := syscall.Statfs(path, &st); err != nil {
			return 0, err
		}
		return int64(st.Bavail) * int64(st.Bsize), nil // #nosec G115 -- block counts and sizes fit int64
	}
	chownDir = os.Chown
	nowFunc  = time.Now
	// dbReadyTimeout bounds the wait for the new database to accept
	// connections; dbReadyInterval separates the probes.
	dbReadyTimeout  = 3 * time.Minute
	dbReadyInterval = 2 * time.Second
)

// stagingDirName holds dumps next to the data directory so they share its
// filesystem; the dump of a database is as big as the database.
const stagingDirName = ".homestead-upgrade"

// upgradeState is what one upgrade run has done so far, so a failure at
// any step undoes exactly that much.
type upgradeState struct {
	req        UpdateRequest
	up         DatabaseUpgrade
	manifest   catalog.Manifest
	oldDir     string // where the old data directory is kept
	stageDir   string // holds the dump
	dumpPath   string
	composeRaw []byte // compose.yaml before the rewrite
	composeMod os.FileMode
	quiesced   bool // dependents stopped
	stopped    bool // whole stack stopped
	moved      bool // old data directory renamed away
	rewrote    bool // compose.yaml rewritten to the new major
}

// retainedName names the kept old data directory.
func retainedName(dataDir, engine string, fromMajor int, at time.Time) string {
	return fmt.Sprintf("%s.%s%d-%s", dataDir, engine, fromMajor, at.UTC().Format("200601021504"))
}

// upgradeSteps returns the visible steps of a database major upgrade, in
// order, given the shared state. The caller places the backup and pull
// steps before them.
func upgradeSteps(req UpdateRequest, state *upgradeState) (preflight, run []operation.StepDef) {
	up := state.up
	// guard rolls a failure back once the upgrade has touched the stack.
	guard := func(name string, fn func(ctx context.Context) error) operation.StepDef {
		return operation.StepDef{Name: name, Run: func(ctx context.Context) error {
			if err := fn(ctx); err != nil {
				return state.rollback(ctx, err)
			}
			return nil
		}}
	}
	preflight = []operation.StepDef{{Name: "database-preflight", Run: func(ctx context.Context) error {
		return state.preflight()
	}}}
	run = []operation.StepDef{
		guard("database-dump", state.dump),
		guard("database-stop", func(ctx context.Context) error {
			state.stopped = true
			_, err := execCompose(ctx, req.StackDir, req.Package, "stop")
			return err
		}),
		guard("database-move-aside", func(context.Context) error { return state.moveAside() }),
		guard("database-rewrite", func(context.Context) error { return state.rewrite() }),
		guard("database-start", func(ctx context.Context) error {
			if err := checkCraftStart(ctx, req.StackDir, req.Package); err != nil {
				return err
			}
			if _, err := execCompose(ctx, req.StackDir, req.Package, "up", "-d", up.Service); err != nil {
				return err
			}
			return state.waitReady(ctx)
		}),
		guard("database-restore", func(ctx context.Context) error { return state.restore(ctx) }),
		guard("up", func(ctx context.Context) error {
			if err := checkCraftStart(ctx, req.StackDir, req.Package); err != nil {
				return err
			}
			if _, err := execCompose(ctx, req.StackDir, req.Package, "up", "-d"); err != nil {
				return err
			}
			return verifyHealthy(ctx, req.StackDir, req.Package, req.Moves)
		}),
		{Name: "database-finish (old data kept at " + state.oldDir + ")", Run: func(ctx context.Context) error {
			return state.finish()
		}},
	}
	return preflight, run
}

// preflight checks the data directory exists and the filesystem holds a
// restored copy plus the dump, before anything is touched.
func (s *upgradeState) preflight() error {
	up := s.up
	if up.DataDir == "" {
		return fmt.Errorf("update: database upgrade of %s: its data directory is unknown (no bind mount of %s in the stack)", up.Service, up.DataTarget)
	}
	info, err := os.Stat(up.DataDir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("update: database upgrade of %s: data directory %s does not exist", up.Service, up.DataDir)
	}
	size, err := treeSize(up.DataDir)
	if err != nil {
		return fmt.Errorf("update: database upgrade of %s: measure %s: %w", up.Service, up.DataDir, err)
	}
	need := 2*size + upgradeHeadroom
	free, err := freeBytes(filepath.Dir(up.DataDir))
	if err != nil {
		return fmt.Errorf("update: database upgrade of %s: free space of %s: %w", up.Service, filepath.Dir(up.DataDir), err)
	}
	if free < need {
		return fmt.Errorf("update: database upgrade of %s refused: %s holds %d bytes and the upgrade needs %d bytes free (a restored copy plus the dump) but only %d are free on its filesystem",
			up.Service, up.DataDir, size, need, free)
	}
	return nil
}

func (s *upgradeState) container() string { return s.req.Package + "-" + s.up.Service }

func (s *upgradeState) dump(ctx context.Context) error {
	if len(s.up.Dependents) > 0 {
		s.quiesced = true
		args := append([]string{"stop"}, s.up.Dependents...)
		if _, err := execCompose(ctx, s.req.StackDir, s.req.Package, args...); err != nil {
			return err
		}
	}
	s.quiesced = true
	if err := os.MkdirAll(s.stageDir, 0o700); err != nil {
		return fmt.Errorf("update: staging directory: %w", err)
	}
	if err := os.Chmod(s.stageDir, 0o700); err != nil { // #nosec G302 -- owner-only directory; it needs the execute bit to hold the 0600 dump
		return fmt.Errorf("update: staging directory: %w", err)
	}
	password, err := s.req.DatabasePassword()
	if err != nil {
		return err
	}
	path, err := exportDatabase(ctx, backup.ExportRequest{
		Manifest: s.manifest, Package: s.req.Package, Database: *s.manifest.Database,
		SrcRoot: "/", DestDir: s.stageDir, Container: s.container(), Password: password,
	})
	if path != "" {
		s.dumpPath = path
		_ = os.Chmod(path, 0o600)
	}
	if err != nil {
		return fmt.Errorf("update: dump %s: %w", s.up.Service, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		return fmt.Errorf("update: dump of %s is empty or missing (%s)", s.up.Service, path)
	}
	return nil
}

// moveAside renames the old data directory to its retained name and puts
// an empty directory with the declared mode and owner in its place.
func (s *upgradeState) moveAside() error {
	if _, err := os.Lstat(s.oldDir); err == nil {
		return fmt.Errorf("update: %s already exists; refusing to overwrite retained data", s.oldDir)
	}
	if err := os.Rename(s.up.DataDir, s.oldDir); err != nil {
		return fmt.Errorf("update: move %s aside: %w", s.up.DataDir, err)
	}
	s.moved = true
	data, ok := s.dataPath()
	if !ok {
		return fmt.Errorf("update: %s has no database data mount at %s", s.up.Service, s.up.DataTarget)
	}
	mode, err := data.DirMode()
	if err != nil {
		return err
	}
	if err := os.Mkdir(s.up.DataDir, mode); err != nil {
		return fmt.Errorf("update: recreate %s: %w", s.up.DataDir, err)
	}
	if err := os.Chmod(s.up.DataDir, mode); err != nil {
		return fmt.Errorf("update: chmod %s: %w", s.up.DataDir, err)
	}
	uid, gid := data.Owner()
	if err := chownDir(s.up.DataDir, uid, gid); err != nil {
		return fmt.Errorf("update: chown %s: %w", s.up.DataDir, err)
	}
	return nil
}

func (s *upgradeState) dataPath() (catalog.DataPath, bool) {
	for _, svc := range s.manifest.Services {
		if svc.Name != s.up.Service {
			continue
		}
		for _, data := range svc.Data {
			if data.Target == s.up.DataTarget && !data.Ephemeral {
				return data, true
			}
		}
	}
	return catalog.DataPath{}, false
}

// rewrite points compose.yaml at the new images and, for a postgres 18+
// image whose data mount is /var/lib/postgresql/data, sets PGDATA there
// (the official image otherwise refuses that mount).
func (s *upgradeState) rewrite() error {
	path := filepath.Join(s.req.StackDir, composeYAMLName)
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("update: stat compose: %w", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("update: read compose: %w", err)
	}
	s.composeRaw, s.composeMod = raw, info.Mode().Perm()
	s.rewrote = true
	if err := rewriteImages(s.req.StackDir, s.req.Moves,
		func(move ServiceUpdate) string { return move.Current },
		func(move ServiceUpdate) string { return move.Target }); err != nil {
		return err
	}
	target := ""
	for _, move := range s.req.Moves {
		if move.Service == s.up.Service {
			target = move.Target
		}
	}
	if s.up.Engine == string(catalog.DatabasePostgres) && s.up.DataTarget == "/var/lib/postgresql/data" && catalog.PostgresNeedsPGDATA(target) {
		return setServiceEnv(s.req.StackDir, s.up.Service, "PGDATA", s.up.DataTarget)
	}
	return nil
}

// setServiceEnv adds one environment variable to a service in compose.yaml
// unless it is already set.
func setServiceEnv(stackDir, service, key, value string) error {
	path := filepath.Join(stackDir, composeYAMLName)
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("update: read compose: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	var document yaml.Node
	if err := yaml.Unmarshal(raw, &document); err != nil || len(document.Content) != 1 {
		return fmt.Errorf("update: parse compose: %v", err)
	}
	svc := mappingValue(mappingValue(document.Content[0], "services"), service)
	if svc == nil || svc.Kind != yaml.MappingNode {
		return fmt.Errorf("update: service %q not found in compose", service)
	}
	env := mappingValue(svc, "environment")
	if env == nil {
		env = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		svc.Content = append(svc.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "environment"}, env)
	}
	if env.Kind != yaml.MappingNode {
		return fmt.Errorf("update: service %q environment is not a mapping", service)
	}
	if mappingValue(env, key) != nil {
		return nil
	}
	env.Content = append(env.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	var body bytes.Buffer
	encoder := yaml.NewEncoder(&body)
	encoder.SetIndent(2)
	if err := encoder.Encode(&document); err != nil {
		return fmt.Errorf("update: render compose: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, body.Bytes(), info.Mode().Perm())
}

// readyScript pings the server over TCP, which the official images only
// open after their first-start initialisation is done.
func readyCommand(engine string) []string {
	switch engine {
	case string(catalog.DatabasePostgres):
		return []string{"sh", "-c", `exec pg_isready -h "$(hostname)" -q`}
	case string(catalog.DatabaseMariaDB):
		return []string{"mariadb-admin", "ping", "--host=127.0.0.1", "--silent"}
	default:
		return []string{"mysqladmin", "ping", "--host=127.0.0.1", "--silent"}
	}
}

// waitReady waits, bounded, until the new database accepts connections.
func (s *upgradeState) waitReady(ctx context.Context) error {
	deadline := time.Now().Add(dbReadyTimeout)
	var last error
	for {
		_, last = execStdin(ctx, s.container(), strings.NewReader(""), readyCommand(s.up.Engine)...)
		if last == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("update: %s %d did not accept connections within %s: %v", s.up.Engine, s.up.ToMajor, dbReadyTimeout, last)
		}
		if err := sleepCtx(ctx, dbReadyInterval); err != nil {
			return err
		}
	}
}

// restoreCommand reads the password from the first stdin line, exports it
// inside the shell and runs the engine's own client on the rest of stdin;
// never argv, never the host environment.
func restoreCommand(engine, user, database string) []string {
	switch engine {
	case string(catalog.DatabasePostgres):
		const script = `IFS= read -r PGPASSWORD; export PGPASSWORD; exec psql -h "$(hostname)" --username="$1" --dbname="$2" --no-password --quiet -v ON_ERROR_STOP=1 -o /dev/null`
		return []string{"sh", "-c", script, "sh", user, database}
	case string(catalog.DatabaseMariaDB):
		const script = `IFS= read -r MYSQL_PWD; export MYSQL_PWD; exec mariadb --host=127.0.0.1 --user="$1" "$2"`
		return []string{"sh", "-c", script, "sh", user, database}
	default:
		const script = `IFS= read -r MYSQL_PWD; export MYSQL_PWD; exec mysql --host=127.0.0.1 --user="$1" "$2"`
		return []string{"sh", "-c", script, "sh", user, database}
	}
}

func (s *upgradeState) restore(ctx context.Context) error {
	password, err := s.req.DatabasePassword()
	if err != nil {
		return err
	}
	file, err := os.Open(s.dumpPath)
	if err != nil {
		return fmt.Errorf("update: open dump: %w", err)
	}
	defer file.Close()
	db := s.manifest.Database
	stdin := io.MultiReader(strings.NewReader(password+"\n"), file)
	if _, err := execStdin(ctx, s.container(), stdin, restoreCommand(s.up.Engine, db.Username, db.Database)...); err != nil {
		return fmt.Errorf("update: restore into %s %d: %s", s.up.Engine, s.up.ToMajor, redact(err.Error(), password))
	}
	return nil
}

func redact(text, secret string) string {
	if secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "[redacted]")
}

// finish removes the dump and records the audit entry.
func (s *upgradeState) finish() error {
	_ = os.Remove(s.dumpPath)
	_ = os.Remove(s.stageDir)
	if err := recordFingerprints(s.req); err != nil {
		return err
	}
	s.audit("update.database.upgrade", true, fmt.Sprintf("%s/%s %s %d -> %d by dump and restore; old data kept at %s",
		s.req.Package, s.up.Service, s.up.Engine, s.up.FromMajor, s.up.ToMajor, s.oldDir))
	s.recordRetained()
	return nil
}

// recordRetained notes the kept directory so it is removed after
// RetainedKeep. A failure is logged and audited, never fails the upgrade:
// the directory is then kept until the owner removes it.
func (s *upgradeState) recordRetained() {
	if s.req.Store == nil {
		return
	}
	now := nowFunc()
	err := RecordRetained(s.req.Store, Retained{
		Package: s.req.Package, Service: s.up.Service, Engine: s.up.Engine,
		OldMajor: s.up.FromMajor, NewMajor: s.up.ToMajor,
		DataDir: s.up.DataDir, Path: s.oldDir, SizeBytes: s.up.DataBytes,
		CreatedAt: now, ExpiresAt: now.Add(RetainedKeep),
	})
	if err != nil {
		log.Printf("update: %v", err)
		s.audit("update.database.retained.record", false, fmt.Sprintf("%s/%s: %v; %s will not be removed automatically",
			s.req.Package, s.up.Service, err, s.oldDir))
	}
}

func (s *upgradeState) audit(action string, ok bool, detail string) {
	if s.req.Audit != nil {
		s.req.Audit(action, ok, detail)
	}
}

// RollbackTimeout bounds a database upgrade rollback, which runs on its
// own context so cancelling the upgrade never cancels its recovery. It
// covers stop, start and a full verifyHealthy wait.
var RollbackTimeout = 15 * time.Minute

// rollback undoes what the run did: stops the stack, discards the new
// data directory, puts the old one back, restores compose.yaml, and
// starts and verifies the old stack. The dump stays on disk and is named
// in the error. The returned error always carries the original failure.
func (s *upgradeState) rollback(ctx context.Context, cause error) error {
	// Recovery must outlive the upgrade: an owner cancelling the upgrade
	// cancels ctx, and a cancelled context would fail every rollback
	// command and leave the app down. Bound it independently instead.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), RollbackTimeout)
	defer cancel()
	var notes []string
	failed := false
	step := func(label string, err error) {
		if err != nil {
			failed = true
			notes = append(notes, label+": "+err.Error())
		}
	}
	stopFailed := false
	if s.stopped || s.moved || s.rewrote {
		_, err := execCompose(ctx, s.req.StackDir, s.req.Package, "stop")
		step("stop", err)
		stopFailed = err != nil
	}
	if s.moved && stopFailed {
		// The new database may still be running on its bind mount: never
		// delete or swap directories under it. Leave both for the owner.
		notes = append(notes, fmt.Sprintf("data directories left untouched because the stack did not stop: new data at %s", s.up.DataDir))
	} else if s.moved {
		step("discard new data directory", os.RemoveAll(s.up.DataDir))
		step("restore old data directory", os.Rename(s.oldDir, s.up.DataDir))
	}
	if s.rewrote && s.composeRaw != nil {
		step("restore compose.yaml", os.WriteFile(filepath.Join(s.req.StackDir, composeYAMLName), s.composeRaw, s.composeMod))
		step("record fingerprints", recordFingerprints(s.req))
	}
	if !failed {
		if err := checkCraftStart(ctx, s.req.StackDir, s.req.Package); err != nil {
			step("start", err)
		} else if _, err := execCompose(ctx, s.req.StackDir, s.req.Package, "up", "-d"); err != nil {
			step("start", err)
		} else if err := verifyHealthy(ctx, s.req.StackDir, s.req.Package, s.req.Moves); err != nil {
			step("verify", err)
		}
	}
	outcome := "rolled back: old data directory and images restored, stack healthy"
	if failed {
		outcome = "ROLLBACK INCOMPLETE (" + strings.Join(notes, "; ") + ")"
		if s.moved {
			outcome += fmt.Sprintf("; old data is at %s", s.oldDir)
		}
	}
	dump := ""
	if s.dumpPath != "" {
		if _, err := os.Stat(s.dumpPath); err == nil {
			dump = fmt.Sprintf("; the dump is kept at %s", s.dumpPath)
		}
	}
	s.audit("update.database.upgrade", false, fmt.Sprintf("%s/%s %s %d -> %d failed: %v; %s", s.req.Package, s.up.Service, s.up.Engine, s.up.FromMajor, s.up.ToMajor, cause, outcome))
	return fmt.Errorf("%v (%s%s)", cause, outcome, dump)
}
