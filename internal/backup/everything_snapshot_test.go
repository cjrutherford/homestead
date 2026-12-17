package backup

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"

	"homestead/internal/catalog"
	"homestead/internal/operation"
)

// everythingStyleJob is an app keeping one SQLite file in data/bridge.db
// inside its package tree (S543), with committed rows only in the -wal file.
// The returned closer ends the writer.
func everythingStyleJob(t *testing.T, mount, dest string) (Job, string) {
	t.Helper()
	dataDir := filepath.Join(mount, "notes", "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(dataDir, "bridge.db")
	db, err := sql.Open("sqlite", "file:"+live)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		`PRAGMA journal_mode=WAL`,
		`PRAGMA wal_autocheckpoint=0`,
		`CREATE TABLE objects (k TEXT PRIMARY KEY, v TEXT)`,
		`INSERT INTO objects VALUES ('a','one'),('b','two')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if info, err := os.Stat(live + "-wal"); err != nil || info.Size() == 0 {
		t.Fatalf("fixture has no WAL content: %v", err)
	}
	m := scheduleManifest()
	m.Name = "notes"
	m.Exposure.Package = "notes"
	m.Database = &catalog.DatabaseBackup{Service: "db", Kind: catalog.DatabaseSQLite, Path: "data/bridge.db"}
	m.Hooks = nil
	return Job{
		Manifest: m, Package: "notes",
		Sources:   []Source{{Mountpoint: mount, Path: "notes", Class: "application"}},
		Container: "notes", SrcRoot: filepath.Join(mount, "notes"),
		DestRoot: dest, Retain: 2,
	}, live
}

func runOK(t *testing.T, def operation.Definition) {
	t.Helper()
	runner := openJobRunner(t)
	op, err := runner.Start(context.Background(), def, "")
	if err != nil {
		t.Fatal(err)
	}
	done, err := runner.Wait(context.Background(), op.ID)
	if err != nil || done.Status != operation.StatusSucceeded {
		t.Fatalf("status = %q err=%v (%+v)", done.Status, err, done)
	}
}

func countRows(t *testing.T, file string) int {
	t.Helper()
	if err := checkSQLite(file); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM objects`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSQLiteSnapshotRestoresOverTornLiveFile(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		name := "plain"
		if encrypted {
			name = "encrypted"
		}
		t.Run(name, func(t *testing.T) {
			mount, dest := t.TempDir(), t.TempDir()
			job, live := everythingStyleJob(t, mount, dest)
			var identities []age.Identity
			if encrypted {
				id, _ := age.GenerateX25519Identity()
				job.Recipients, identities = []age.Recipient{id.Recipient()}, []age.Identity{id}
			}
			def, err := JobDefinition(job, fixedJobTime)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(stepNames(def), "export:db") {
				t.Fatalf("no export step in %s", stepNames(def))
			}
			runOK(t, def)
			runs, err := ListRuns(dest, "notes")
			if err != nil || len(runs) != 1 || runs[0].Manifest.Database == nil {
				t.Fatalf("runs = %+v err=%v", runs, err)
			}
			if !encrypted {
				// The copied live file is what a torn capture looks like.
				if err := os.WriteFile(filepath.Join(runs[0].Dir, "application", "notes", "data", "bridge.db"), []byte("torn"), 0o600); err != nil {
					t.Fatal(err)
				}
				if n := countRows(t, filepath.Join(runs[0].Dir, "bridge.db")); n != 2 {
					t.Fatalf("snapshot rows = %d", n)
				}
			}
			// The live files are now wrong in the way a crash leaves them.
			if err := os.WriteFile(live, []byte("garbage"), 0o600); err != nil {
				t.Fatal(err)
			}
			plan, err := PlanRestore(runs[0], nil)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Snapshot == nil || len(plan.Notes) != 1 || !strings.Contains(plan.Notes[0], "consistent snapshot") {
				t.Fatalf("plan = %+v", plan)
			}
			rdef, err := RestoreDefinition(plan, identities...)
			if err != nil {
				t.Fatal(err)
			}
			runOK(t, rdef)
			if n := countRows(t, live); n != 2 {
				t.Fatalf("restored rows = %d, want 2", n)
			}
			for _, s := range journalSuffixes {
				if _, err := os.Stat(live + s); !os.IsNotExist(err) {
					t.Errorf("%s left after restore", live+s)
				}
			}
		})
	}
}

func TestOlderRunWithoutSnapshotRestoresAsBefore(t *testing.T) {
	mount, dest := t.TempDir(), t.TempDir()
	job, live := everythingStyleJob(t, mount, dest)
	job.Manifest.Database = nil
	def, err := JobDefinition(job, fixedJobTime)
	if err != nil {
		t.Fatal(err)
	}
	runOK(t, def)
	runs, _ := ListRuns(dest, "notes")
	if len(runs) != 1 || runs[0].Manifest.Database != nil {
		t.Fatalf("runs = %+v", runs)
	}
	if err := os.WriteFile(live, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanRestore(runs[0], nil)
	if err != nil || plan.Snapshot != nil || len(plan.Notes) != 0 {
		t.Fatalf("plan = %+v err=%v", plan, err)
	}
	rdef, err := RestoreDefinition(plan)
	if err != nil {
		t.Fatal(err)
	}
	runOK(t, rdef)
	raw, _ := os.ReadFile(live)
	if len(raw) == 0 || string(raw) == "garbage" {
		t.Fatal("tree restore did not put the live file back")
	}
}

func stepNames(def operation.Definition) string {
	var names []string
	for _, s := range def.Steps {
		names = append(names, s.Name)
	}
	return strings.Join(names, ",")
}
