package update

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homestead/internal/catalog"
	"homestead/internal/operation"
	"homestead/internal/storage"
)

// These tests run real containers (HOMESTEAD_DOCKER_TESTS=1): a real
// compose stack, the real exporter, the real restore, the real verifier.

type dockerDB struct {
	engine    catalog.DatabaseKind
	image     string // repository without tag
	env       string // compose environment block (indented)
	dataMount string
	health    string
	client    func(sql string) []string
}

var dockerPostgres = dockerDB{
	engine: catalog.DatabasePostgres, image: "docker.io/library/postgres",
	env:       "      POSTGRES_USER: photos\n      POSTGRES_DB: photos\n      POSTGRES_PASSWORD: itest-pw\n",
	dataMount: "/var/lib/postgresql/data",
	health:    `["CMD-SHELL", "pg_isready -h $$(hostname) -U photos"]`,
	client: func(sql string) []string {
		return []string{"sh", "-c", `PGPASSWORD=itest-pw psql -h "$(hostname)" -U photos -d photos -At -c "$1"`, "sh", sql}
	},
}

var dockerMariaDB = dockerDB{
	engine: catalog.DatabaseMariaDB, image: "docker.io/library/mariadb",
	env:       "      MARIADB_ROOT_PASSWORD: root-pw\n      MARIADB_DATABASE: photos\n      MARIADB_USER: photos\n      MARIADB_PASSWORD: itest-pw\n",
	dataMount: "/var/lib/mysql",
	health:    `["CMD", "healthcheck.sh", "--connect", "--innodb_initialized"]`,
	client: func(sql string) []string {
		return []string{"sh", "-c", `MYSQL_PWD=itest-pw mariadb --host=127.0.0.1 --user=photos photos -N -e "$1"`, "sh", sql}
	},
}

func dockerCmd(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestDockerPostgresMajorUpgrades(t *testing.T) {
	if os.Getenv("HOMESTEAD_DOCKER_TESTS") != "1" {
		t.Skip("set HOMESTEAD_DOCKER_TESTS=1 to run the real-container upgrade tests")
	}
	for _, tc := range []struct{ name, from, to, project string }{
		{"16 to 17", "16-alpine", "17-alpine", "pgitest17"},
		{"16 to 18", "16-alpine", "18-alpine", "pgitest18"},
	} {
		t.Run(tc.name, func(t *testing.T) { runDockerUpgrade(t, dockerPostgres, tc.from, tc.to, tc.project) })
	}
}

func TestDockerMariaDBMajorUpgrade(t *testing.T) {
	if os.Getenv("HOMESTEAD_DOCKER_TESTS") != "1" {
		t.Skip("set HOMESTEAD_DOCKER_TESTS=1 to run the real-container upgrade tests")
	}
	runDockerUpgrade(t, dockerMariaDB, "10.11", "11.8", "mariaitest")
}

func runDockerUpgrade(t *testing.T, db dockerDB, fromTag, toTag, project string) {
	// Longer waits than the unit tests' shortened ones.
	oldHT, oldSW, oldPI, oldRT, oldRI := healthTimeout, stabilityWindow, pollInterval, dbReadyTimeout, dbReadyInterval
	healthTimeout, stabilityWindow, pollInterval, dbReadyTimeout, dbReadyInterval = 3*time.Minute, 3*time.Second, time.Second, 3*time.Minute, time.Second
	// The daemon runs as root and can read the container-owned data; this
	// test runs unprivileged, so the size comes from a container instead.
	oldSize := treeSize
	treeSize = func(dir string) (int64, error) {
		out, err := exec.Command("docker", "run", "--rm", "-v", dir+":/d:ro", "alpine", "du", "-sb", "/d").Output()
		if err != nil {
			return 0, err
		}
		var n int64
		_, err = fmt.Sscan(string(out), &n)
		return n, err
	}
	t.Cleanup(func() {
		treeSize = oldSize
		healthTimeout, stabilityWindow, pollInterval, dbReadyTimeout, dbReadyInterval = oldHT, oldSW, oldPI, oldRT, oldRI
	})

	// The container chowns the data, so a plain RemoveAll cannot clean up:
	// an alpine container empties the tree first.
	root, err := os.MkdirTemp("", "homestead-dbupgrade-")
	if err != nil {
		t.Fatal(err)
	}
	stack := filepath.Join(root, "stack")
	dataDir := filepath.Join(root, "apps", project, "db")
	for _, dir := range []string{stack, dataDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = exec.Command("docker", "compose", "--project-directory", stack, "--project-name", project, "down", "-v", "--remove-orphans", "-t", "2").Run()
		_ = exec.Command("docker", "run", "--rm", "-v", root+":/x", "alpine", "find", "/x", "-mindepth", "1", "-delete").Run()
		_ = os.RemoveAll(root)
	})

	compose := fmt.Sprintf(`name: %[1]s
services:
  web:
    image: alpine:latest
    command: ["sleep", "3600"]
  worker:
    image: alpine:latest
    command: ["sleep", "3600"]
  database:
    image: %[2]s:%[3]s
    container_name: %[1]s-database
    environment:
%[4]s    volumes:
    - type: bind
      source: %[5]s
      target: %[6]s
    healthcheck:
      test: %[7]s
      interval: 2s
      timeout: 5s
      retries: 60
`, project, db.image, fromTag, db.env, dataDir, db.dataMount, db.health)
	if err := os.WriteFile(filepath.Join(stack, "compose.yaml"), []byte(compose), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := execCompose(ctx, stack, project, "up", "-d", "--wait", "--wait-timeout", "180"); err != nil {
		t.Fatalf("start old stack: %v", err)
	}
	container := project + "-database"
	var create, insert string
	if db.engine == catalog.DatabasePostgres {
		create, insert = "CREATE TABLE items (id int primary key, name text)", "INSERT INTO items SELECT g, 'row-' || g FROM generate_series(1, 500) g"
	} else {
		create, insert = "CREATE TABLE items (id int primary key, name varchar(40))", "INSERT INTO items (id, name) SELECT seq, CONCAT('row-', seq) FROM seq_1_to_500"
	}
	for _, sql := range []string{create, insert} {
		dockerCmd(t, append([]string{"exec", container}, db.client(sql)...)...)
	}

	manifest := dbManifest(func(m *catalog.Manifest) {
		m.Database = &catalog.DatabaseBackup{Service: "database", Kind: db.engine, Database: "photos", Username: "photos"}
		m.Services = append(m.Services[:2:2], catalog.Service{
			Name: "database", Image: pin(db.image + ":" + toTag),
			Data: []catalog.DataPath{{Target: db.dataMount, Class: storage.ClassApplication, Subpath: "db", Database: true, Mode: "0700"}},
		})
	})
	manifest.Name = project
	manifest.Exposure.Package = project
	running := map[string]string{"database": db.image + ":" + fromTag}
	plan, err := PlanUpdate(manifest, running, nil, nil)
	if err != nil {
		t.Fatalf("PlanUpdate: %v", err)
	}
	// The manifest must pin a digest; the real stack runs the plain tag.
	plan.Services[0].Target, plan.Services[0].Digest = db.image+":"+toTag, ""
	plan.ResolveDatabaseData(stack)
	if len(plan.DatabaseUpgrades) != 1 || plan.DatabaseUpgrades[0].DataDir != dataDir {
		t.Fatalf("plan = %+v", plan.DatabaseUpgrades)
	}
	req := UpdateRequest{
		Package: project, StackDir: stack, Moves: plan.Services, Upgrades: plan.DatabaseUpgrades,
		Manifest:         &manifest,
		DatabasePassword: func() (string, error) { return "itest-pw", nil },
		Backup:           func(context.Context) error { return nil },
		Audit:            func(action string, ok bool, detail string) { t.Logf("audit: %s ok=%v %s", action, ok, detail) },
	}
	done := runUpdate(t, req)
	if done.Status != operation.StatusSucceeded {
		t.Fatalf("upgrade %s -> %s: status %s: %s", fromTag, toTag, done.Status, done.Error)
	}
	count := dockerCmd(t, append([]string{"exec", container}, db.client("SELECT count(*) FROM items")...)...)
	if count != "500" {
		t.Fatalf("rows after upgrade = %q, want 500", count)
	}
	last := dockerCmd(t, append([]string{"exec", container}, db.client("SELECT name FROM items WHERE id = 500")...)...)
	if last != "row-500" {
		t.Fatalf("row 500 = %q", last)
	}
	version := dockerCmd(t, append([]string{"exec", container}, db.client("SELECT version()")...)...)
	t.Logf("%s -> %s ok: 500 rows; server: %s", fromTag, toTag, version)
	retained, _ := filepath.Glob(dataDir + ".*")
	if len(retained) != 1 {
		t.Fatalf("retained old data = %v", retained)
	}
	text, _ := os.ReadFile(filepath.Join(stack, "compose.yaml"))
	if db.engine == catalog.DatabasePostgres && strings.HasPrefix(toTag, "18") && !strings.Contains(string(text), "PGDATA: "+db.dataMount) {
		t.Fatalf("PGDATA missing for postgres 18:\n%s", text)
	}
}
