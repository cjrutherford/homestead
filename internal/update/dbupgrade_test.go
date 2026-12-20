package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"homestead/internal/backup"
	"homestead/internal/catalog"
	"homestead/internal/operation"
	"homestead/internal/storage"
)

const (
	pgOld = "docker.io/library/postgres:16-alpine"
	pgNew = "docker.io/library/postgres:17-alpine"
)

// dbManifest is a stack with a web service and a postgres database block.
func dbManifest(mut func(*catalog.Manifest)) catalog.Manifest {
	m := planManifest()
	m.Requirements.Storage = []catalog.StorageNeed{{Class: storage.ClassApplication, MinBytes: 1 << 20}}
	m.Services = append(m.Services, catalog.Service{
		Name: "postgresql", Image: pin(pgNew),
		Data: []catalog.DataPath{{Target: "/var/lib/postgresql/data", Class: storage.ClassApplication,
			Subpath: "postgres", Database: true, Mode: "0700"}},
	})
	m.Database = &catalog.DatabaseBackup{Service: "postgresql", Kind: catalog.DatabasePostgres,
		Database: "photos", Username: "photos"}
	if mut != nil {
		mut(&m)
	}
	return m
}

func dbRunning(old string) map[string]string {
	return map[string]string{"web": pin("example/web:2.1.0"), "worker": pin("example/worker:1.0.0"), "postgresql": pin(old)}
}

func TestPlanCreatesDatabaseUpgrade(t *testing.T) {
	plan, err := PlanUpdate(dbManifest(nil), dbRunning(pgOld), nil, &fakeResolver{})
	if err != nil {
		t.Fatalf("PlanUpdate: %v", err)
	}
	if len(plan.DatabaseUpgrades) != 1 {
		t.Fatalf("upgrades = %+v", plan.DatabaseUpgrades)
	}
	up := plan.DatabaseUpgrades[0]
	if up.Service != "postgresql" || up.Engine != "postgres" || up.FromMajor != 16 || up.ToMajor != 17 ||
		up.DataTarget != "/var/lib/postgresql/data" || strings.Join(up.Dependents, ",") != "web,worker" {
		t.Fatalf("upgrade = %+v", up)
	}
	if !plan.Backup || !strings.Contains(plan.BackupWhy, "database major upgrade") {
		t.Fatalf("backup = %v %q", plan.Backup, plan.BackupWhy)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "dump and restore") || !strings.Contains(plan.Warnings[0], "14 days") {
		t.Fatalf("warnings = %v", plan.Warnings)
	}
	// An upgrade is not also reported as an ordinary major jump.
	if strings.Contains(plan.Warnings[0], "expect migrations") {
		t.Fatalf("warning = %q", plan.Warnings[0])
	}
}

func TestPlanRefusesUnsupportedDatabaseMajors(t *testing.T) {
	cases := map[string]func(*catalog.Manifest){
		"manifest opts out": func(m *catalog.Manifest) { m.Database.MajorUpgrade = catalog.MajorUpgradeRefuse },
		"no database block": func(m *catalog.Manifest) { m.Database = nil },
		"another service":   func(m *catalog.Manifest) { m.Database.Service = "web" },
		"sqlite block": func(m *catalog.Manifest) {
			m.Database = &catalog.DatabaseBackup{Service: "postgresql", Kind: catalog.DatabaseSQLite, Path: "x.db"}
		},
		"no database data mount": func(m *catalog.Manifest) { m.Services[2].Data = nil },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := PlanUpdate(dbManifest(mut), dbRunning(pgOld), nil, &fakeResolver{})
			var refused *RefusedError
			if !errors.As(err, &refused) || !strings.Contains(refused.Reason, "does not do yet") {
				t.Fatalf("err = %v, want the S559 refusal", err)
			}
		})
	}
	t.Run("mongo", func(t *testing.T) {
		m := dbManifest(func(m *catalog.Manifest) { m.Database = nil; m.Services[2].Image = pin("docker.io/library/mongo:8") })
		running := dbRunning("docker.io/library/mongo:7")
		if _, err := PlanUpdate(m, running, nil, &fakeResolver{}); err == nil {
			t.Fatal("mongo 7 -> 8 planned")
		}
	})
	t.Run("unparseable tag is not claimed to differ", func(t *testing.T) {
		plan, err := PlanUpdate(dbManifest(nil), dbRunning("docker.io/library/postgres:latest"), nil, &fakeResolver{})
		if err != nil || len(plan.DatabaseUpgrades) != 0 {
			t.Fatalf("plan = %+v, err = %v", plan, err)
		}
	})
}

func TestImmichManifestOptsOut(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	immich, err := entries.Get("immich")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if immich.Database == nil || immich.Database.SupportsMajorUpgrade() {
		t.Fatalf("immich database block = %+v", immich.Database)
	}
	authentik, err := entries.Get("authentik")
	if err != nil || !authentik.Database.SupportsMajorUpgrade() {
		t.Fatalf("authentik database block = %+v, err = %v", authentik.Database, err)
	}
}

func TestDatabaseMajorUpgradeValidation(t *testing.T) {
	db := catalog.DatabaseBackup{Service: "s", Kind: catalog.DatabasePostgres, Database: "d", Username: "u", MajorUpgrade: "pg_upgrade"}
	if err := db.Validate(map[string]bool{"s": true}); err == nil {
		t.Fatal("unknown majorupgrade accepted")
	}
	db.MajorUpgrade = catalog.MajorUpgradeRefuse
	if err := db.Validate(map[string]bool{"s": true}); err != nil {
		t.Fatalf("refuse rejected: %v", err)
	}
	lite := catalog.DatabaseBackup{Service: "s", Kind: catalog.DatabaseSQLite, Path: "a.db", MajorUpgrade: catalog.MajorUpgradeDumpRestore}
	if err := lite.Validate(map[string]bool{"s": true}); err == nil {
		t.Fatal("sqlite majorupgrade accepted")
	}
}

// dbFixture is a stack with real directories and stubbed docker.
type dbFixture struct {
	t        *testing.T
	root     string
	stack    string
	dataDir  string
	manifest catalog.Manifest
	req      UpdateRequest
	mu       sync.Mutex
	calls    []string
	stdins   []string
	audits   []string
	fullUps  int
	// failCompose returns an error for a compose call (joined args).
	failCompose func(joined string, fullUps int) error
	failStdin   func(args []string) error
	failExport  error
	free        int64
	psBad       func(fullUps int) bool
}

func newDBFixture(t *testing.T) *dbFixture {
	t.Helper()
	f := &dbFixture{t: t, root: t.TempDir(), free: 1 << 40}
	f.dataDir = filepath.Join(f.root, "photos", "postgres")
	if err := os.MkdirAll(f.dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dataDir, "PG_VERSION"), []byte("16\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.stack = t.TempDir()
	compose := "name: photos\nservices:\n  web:\n    image: " + pin("example/web:2.1.0") + "\n" +
		"  postgresql:\n    image: " + pin(pgOld) + "\n    volumes:\n    - type: bind\n      source: " + f.dataDir +
		"\n      target: /var/lib/postgresql/data\n"
	if err := os.WriteFile(filepath.Join(f.stack, "compose.yaml"), []byte(compose), 0o644); err != nil {
		t.Fatal(err)
	}
	f.manifest = dbManifest(nil)
	plan, err := PlanUpdate(f.manifest, dbRunning(pgOld), nil, &fakeResolver{})
	if err != nil {
		t.Fatal(err)
	}
	plan.ResolveDatabaseData(f.stack)
	if plan.DatabaseUpgrades[0].DataDir != f.dataDir {
		t.Fatalf("resolved data dir = %q", plan.DatabaseUpgrades[0].DataDir)
	}
	f.req = UpdateRequest{
		Package: "photos", StackDir: f.stack, Moves: plan.Services, Upgrades: plan.DatabaseUpgrades,
		Manifest:         &f.manifest,
		DatabasePassword: func() (string, error) { return "s3cret-pw", nil },
		Backup:           func(context.Context) error { f.record("BACKUP"); return nil },
		Audit: func(action string, ok bool, detail string) {
			f.audits = append(f.audits, fmt.Sprintf("%s ok=%v %s", action, ok, detail))
		},
	}
	f.stubs()
	return f
}

func (f *dbFixture) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *dbFixture) stubs() {
	t := f.t
	oldCompose, oldStdin, oldExport, oldFree, oldNow := execCompose, execStdin, exportDatabase, freeBytes, nowFunc
	oldReady, oldInterval := dbReadyTimeout, dbReadyInterval
	t.Cleanup(func() {
		execCompose, execStdin, exportDatabase, freeBytes, nowFunc = oldCompose, oldStdin, oldExport, oldFree, oldNow
		dbReadyTimeout, dbReadyInterval = oldReady, oldInterval
	})
	dbReadyTimeout, dbReadyInterval = 20*time.Millisecond, time.Millisecond
	nowFunc = func() time.Time { return time.Date(2026, 12, 20, 13, 5, 9, 0, time.UTC) }
	freeBytes = func(string) (int64, error) { return f.free, nil }
	execCompose = func(_ context.Context, _, _ string, args ...string) (string, error) {
		joined := strings.Join(args, " ")
		if args[0] == "ps" {
			f.mu.Lock()
			bad := f.psBad != nil && f.psBad(f.fullUps)
			f.mu.Unlock()
			if bad {
				return `{"Service":"web","State":"running"}` + "\n" + `{"Service":"postgresql","State":"running","Health":"unhealthy"}` + "\n", nil
			}
			return `{"Service":"web","State":"running"}` + "\n" + `{"Service":"postgresql","State":"running","Health":"healthy"}` + "\n", nil
		}
		f.record(joined)
		if joined == "up -d" {
			f.mu.Lock()
			f.fullUps++
			f.mu.Unlock()
		}
		if f.failCompose != nil {
			if err := f.failCompose(joined, f.fullUps); err != nil {
				return "", err
			}
		}
		return "ok", nil
	}
	execStdin = func(_ context.Context, container string, stdin io.Reader, args ...string) (string, error) {
		if container != "photos-postgresql" {
			t.Errorf("container = %q", container)
		}
		for _, a := range args {
			if strings.Contains(a, "s3cret-pw") {
				t.Errorf("password in argv: %v", args)
			}
		}
		if f.failStdin != nil {
			if err := f.failStdin(args); err != nil {
				return "", err
			}
		}
		raw, _ := io.ReadAll(stdin)
		kind := "READY"
		if len(args) > 2 && strings.Contains(args[2], "psql") {
			kind = "RESTORE"
		}
		f.record(kind)
		f.mu.Lock()
		f.stdins = append(f.stdins, string(raw))
		f.mu.Unlock()
		return "", nil
	}
	exportDatabase = func(_ context.Context, req backup.ExportRequest) (string, error) {
		f.record("DUMP")
		if req.Password != "s3cret-pw" || req.Container != "photos-postgresql" || req.SrcRoot != "/" {
			t.Errorf("export request = %+v", req)
		}
		if f.failExport != nil {
			return "", f.failExport
		}
		path := filepath.Join(req.DestDir, req.Database.Database+".sql")
		if err := os.WriteFile(path, []byte("CREATE TABLE t (id int);\n"), 0o644); err != nil {
			return "", err
		}
		return path, nil
	}
}

func (f *dbFixture) run() operation.Operation { return runUpdate(f.t, f.req) }

func (f *dbFixture) dataCalls() string {
	return strings.Join(f.calls, " | ")
}

func (f *dbFixture) retained() string {
	return retainedName(f.dataDir, "postgres", 16, time.Date(2026, 12, 20, 13, 5, 9, 0, time.UTC))
}

func (f *dbFixture) composeText() string {
	raw, err := os.ReadFile(filepath.Join(f.stack, "compose.yaml"))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(raw)
}

func TestDatabaseUpgradeSuccess(t *testing.T) {
	f := newDBFixture(t)
	def, err := UpdateDefinition(f.req)
	if err != nil {
		t.Fatalf("UpdateDefinition: %v", err)
	}
	var names []string
	for _, step := range def.Steps {
		names = append(names, strings.SplitN(step.Name, " ", 2)[0])
	}
	want := "database-preflight backup pull database-dump database-stop database-move-aside database-rewrite database-start database-restore up database-finish"
	if strings.Join(names, " ") != want {
		t.Fatalf("steps = %s", strings.Join(names, " "))
	}
	if last := def.Steps[len(def.Steps)-1].Name; !strings.Contains(last, f.retained()) {
		t.Fatalf("finish step %q does not name the retained directory", last)
	}
	done := f.run()
	if done.Status != operation.StatusSucceeded {
		t.Fatalf("status = %s: %+v", done.Status, done)
	}
	wantCalls := "BACKUP | pull | stop web worker | DUMP | stop | up -d postgresql | READY | RESTORE | up -d"
	if f.dataCalls() != wantCalls {
		t.Fatalf("calls = %s\nwant    %s", f.dataCalls(), wantCalls)
	}
	// Old data is kept aside; the fresh directory is empty with the declared mode.
	if _, err := os.Stat(filepath.Join(f.retained(), "PG_VERSION")); err != nil {
		t.Fatalf("old data not retained: %v", err)
	}
	entries, _ := os.ReadDir(f.dataDir)
	info, err := os.Stat(f.dataDir)
	if err != nil || len(entries) != 0 || info.Mode().Perm() != 0o700 {
		t.Fatalf("new data dir: %v %v %d", err, info, len(entries))
	}
	if !strings.Contains(f.composeText(), "postgres:17-alpine") {
		t.Fatalf("pins not rewritten:\n%s", f.composeText())
	}
	// The password is the first stdin line of the restore, then the dump.
	restore := f.stdins[len(f.stdins)-1]
	if restore != "s3cret-pw\nCREATE TABLE t (id int);\n" {
		t.Fatalf("restore stdin = %q", restore)
	}
	// The dump is gone and the audit names the retained directory.
	staging, _ := os.ReadDir(filepath.Join(filepath.Dir(f.dataDir), stagingDirName))
	if len(staging) != 0 {
		t.Fatalf("staging not cleaned: %v", staging)
	}
	if len(f.audits) != 1 || !strings.Contains(f.audits[0], "ok=true") || !strings.Contains(f.audits[0], f.retained()) {
		t.Fatalf("audits = %v", f.audits)
	}
}

func TestDatabaseUpgradePGDATAForPostgres18(t *testing.T) {
	f := newDBFixture(t)
	f.req.Moves[0].Target = pin("docker.io/library/postgres:18-alpine")
	f.req.Upgrades[0].ToMajor = 18
	if done := f.run(); done.Status != operation.StatusSucceeded {
		t.Fatalf("status = %s: %+v", done.Status, done)
	}
	if !strings.Contains(f.composeText(), "PGDATA: /var/lib/postgresql/data") {
		t.Fatalf("PGDATA not set:\n%s", f.composeText())
	}
	// Postgres 17 gets none (checked in the success test's compose).
	g := newDBFixture(t)
	g.run()
	if strings.Contains(g.composeText(), "PGDATA:") {
		t.Fatalf("PGDATA set for 17:\n%s", g.composeText())
	}
}

func TestDatabaseUpgradePreflightRefusesLowSpace(t *testing.T) {
	f := newDBFixture(t)
	f.free = 1024
	done := f.run()
	if done.Status != operation.StatusFailed || !strings.Contains(done.Error, "needs") || !strings.Contains(done.Error, "1024 are free") {
		t.Fatalf("status = %s error = %q", done.Status, done.Error)
	}
	if len(f.calls) != 0 {
		t.Fatalf("something ran before the preflight refused: %v", f.calls)
	}
	// Missing data directory.
	g := newDBFixture(t)
	g.req.Upgrades[0].DataDir = filepath.Join(g.root, "gone")
	if done := g.run(); done.Status != operation.StatusFailed || !strings.Contains(done.Error, "does not exist") {
		t.Fatalf("status = %s error = %q", done.Status, done.Error)
	}
}

func TestDatabaseUpgradeRollsBackEveryFailurePoint(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*dbFixture)
		want  string
		dump  bool
	}{
		{"quiesce fails", func(f *dbFixture) {
			f.failCompose = func(j string, _ int) error {
				if strings.HasPrefix(j, "stop web") {
					return errors.New("stop web boom")
				}
				return nil
			}
		}, "stop web boom", false},
		{"dump fails", func(f *dbFixture) { f.failExport = errors.New("pg_dump boom") }, "pg_dump boom", false},
		{"full stop fails", func(f *dbFixture) {
			f.failCompose = func(j string, _ int) error {
				if j == "stop" && len(f.calls) < 6 {
					return errors.New("stop boom")
				}
				return nil
			}
		}, "stop boom", true},
		{"rewrite fails", func(f *dbFixture) {
			// A compose file whose db image no longer matches the move.
			text := f.composeText()
			text = strings.Replace(text, pin(pgOld), "docker.io/library/postgres:other", 1)
			_ = os.WriteFile(filepath.Join(f.stack, "compose.yaml"), []byte(text), 0o644)
		}, "does not match", true},
		{"database start fails", func(f *dbFixture) {
			f.failCompose = func(j string, _ int) error {
				if j == "up -d postgresql" {
					return errors.New("start boom")
				}
				return nil
			}
		}, "start boom", true},
		{"database never ready", func(f *dbFixture) {
			f.failStdin = func(args []string) error {
				if strings.Contains(strings.Join(args, " "), "pg_isready") {
					return errors.New("not ready")
				}
				return nil
			}
		}, "did not accept connections", true},
		{"restore fails", func(f *dbFixture) {
			f.failStdin = func(args []string) error {
				if len(args) > 2 && strings.Contains(args[2], "psql") {
					return errors.New("psql: ERROR boom s3cret-pw")
				}
				return nil
			}
		}, "psql: ERROR boom [redacted]", true},
		{"stack unhealthy", func(f *dbFixture) {
			f.psBad = func(ups int) bool { return ups == 1 }
		}, "postgresql=running/unhealthy", true},
		{"final up fails", func(f *dbFixture) {
			f.failCompose = func(j string, ups int) error {
				if j == "up -d" && ups == 1 {
					return errors.New("up boom")
				}
				return nil
			}
		}, "up boom", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDBFixture(t)
			tc.setup(f)
			done := f.run()
			if done.Status != operation.StatusFailed || !strings.Contains(done.Error, tc.want) {
				t.Fatalf("status = %s error = %q, want %q", done.Status, done.Error, tc.want)
			}
			if !strings.Contains(done.Error, "rolled back: old data directory and images restored, stack healthy") {
				t.Fatalf("error does not report the rollback: %q", done.Error)
			}
			// The old data is back where it was and nothing is left aside.
			if _, err := os.Stat(filepath.Join(f.dataDir, "PG_VERSION")); err != nil {
				t.Fatalf("old data not restored: %v", err)
			}
			if _, err := os.Stat(f.retained()); !os.IsNotExist(err) {
				t.Fatalf("retained dir still aside: %v", err)
			}
			if text := f.composeText(); strings.Contains(text, "postgres:17") {
				t.Fatalf("pins not rolled back:\n%s", text)
			}
			if tc.dump {
				if !strings.Contains(done.Error, "the dump is kept at") {
					t.Fatalf("error does not name the dump: %q", done.Error)
				}
				path := done.Error[strings.Index(done.Error, "the dump is kept at ")+len("the dump is kept at "):]
				path = strings.TrimRight(path, ")")
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != 0o600 {
					t.Fatalf("kept dump %q: %v %v", path, err, info)
				}
			} else if strings.Contains(done.Error, "the dump is kept") {
				t.Fatalf("no dump existed: %q", done.Error)
			}
			// The rollback restarts the whole stack.
			if !strings.HasSuffix(f.dataCalls(), "up -d") {
				t.Fatalf("calls = %s", f.dataCalls())
			}
			if len(f.audits) != 1 || !strings.Contains(f.audits[0], "ok=false") {
				t.Fatalf("audits = %v", f.audits)
			}
		})
	}
}

func TestDatabaseUpgradeReportsIncompleteRollback(t *testing.T) {
	f := newDBFixture(t)
	f.failExport = nil
	f.failStdin = func(args []string) error {
		if len(args) > 2 && strings.Contains(args[2], "psql") {
			return errors.New("restore boom")
		}
		return nil
	}
	// The final restart of the old stack fails too.
	f.failCompose = func(j string, _ int) error {
		if j == "up -d" {
			return errors.New("daemon down")
		}
		return nil
	}
	done := f.run()
	if !strings.Contains(done.Error, "restore boom") || !strings.Contains(done.Error, "ROLLBACK INCOMPLETE") || !strings.Contains(done.Error, "daemon down") {
		t.Fatalf("error = %q", done.Error)
	}
}

func TestUpgradeRequestValidation(t *testing.T) {
	f := newDBFixture(t)
	bad := f.req
	bad.DatabasePassword = nil
	if err := bad.Validate(); err == nil {
		t.Fatal("upgrade without a password source accepted")
	}
	bad = f.req
	bad.Backup = nil
	if err := bad.Validate(); err == nil {
		t.Fatal("upgrade without a backup accepted")
	}
}

func TestPostgresDataEnv(t *testing.T) {
	m := dbManifest(func(m *catalog.Manifest) { m.Services[2].Image = pin("docker.io/library/postgres:18-alpine") })
	if v, ok := catalog.PostgresDataEnv(m, "postgresql"); !ok || v != "/var/lib/postgresql/data" {
		t.Fatalf("18: %q %v", v, ok)
	}
	if _, ok := catalog.PostgresDataEnv(dbManifest(nil), "postgresql"); ok {
		t.Fatal("17 needs no PGDATA")
	}
	if _, ok := catalog.PostgresDataEnv(m, "web"); ok {
		t.Fatal("web is not the database")
	}
}

func TestDatabaseUpgradeLeavesDataWhenStopFails(t *testing.T) {
	f := newDBFixture(t)
	restoreFailed := false
	f.failStdin = func(args []string) error {
		if len(args) > 2 && strings.Contains(args[2], "psql") {
			restoreFailed = true
			return errors.New("restore boom")
		}
		return nil
	}
	f.failCompose = func(j string, _ int) error {
		if restoreFailed && j == "stop" {
			return errors.New("stop refused")
		}
		return nil
	}
	done := f.run()
	if !strings.Contains(done.Error, "ROLLBACK INCOMPLETE") || !strings.Contains(done.Error, "data directories left untouched") {
		t.Fatalf("error = %q", done.Error)
	}
	if _, err := os.Stat(f.retained()); err != nil {
		t.Fatalf("old data directory was touched: %v", err)
	}
	if _, err := os.Stat(f.dataDir); err != nil {
		t.Fatalf("new data directory was removed: %v", err)
	}
	if strings.Count(f.dataCalls(), "up -d") > 1 {
		t.Fatalf("stack restarted after a failed stop: %s", f.dataCalls())
	}
}

func TestDatabaseRollbackOutlivesCancelledUpgrade(t *testing.T) {
	f := newDBFixture(t)
	inner := execCompose
	execCompose = func(ctx context.Context, dir, project string, args ...string) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return inner(ctx, dir, project, args...)
	}
	s := &upgradeState{req: f.req, up: f.req.Upgrades[0], manifest: f.manifest, stopped: true}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := s.rollback(ctx, errors.New("cancelled by owner"))
	if err == nil || !strings.Contains(err.Error(), "rolled back") || strings.Contains(err.Error(), "INCOMPLETE") {
		t.Fatalf("rollback = %v", err)
	}
	if !strings.Contains(f.dataCalls(), "stop") || !strings.Contains(f.dataCalls(), "up -d") {
		t.Fatalf("calls = %s", f.dataCalls())
	}
}
