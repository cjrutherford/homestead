package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homestead/internal/operation"
	"homestead/internal/store"
)

func openRetainedStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestDatabaseUpgradeRecordsRetainedDirectory(t *testing.T) {
	f := newDBFixture(t)
	f.req.Store = openRetainedStore(t)
	if done := f.run(); done.Status != operation.StatusSucceeded {
		t.Fatalf("status = %s", done.Status)
	}
	rows, err := ListRetained(f.req.Store)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	r := rows[0]
	created := time.Date(2026, 12, 20, 13, 5, 9, 0, time.UTC)
	if r.Package != "photos" || r.Service != "postgresql" || r.Engine != "postgres" || r.OldMajor != 16 || r.NewMajor != 17 ||
		r.Path != f.retained() || r.DataDir != f.dataDir || !r.CreatedAt.Equal(created) || !r.ExpiresAt.Equal(created.Add(14*24*time.Hour)) {
		t.Fatalf("row = %+v", r)
	}
}

func TestDatabaseUpgradeSucceedsWhenRecordingFails(t *testing.T) {
	f := newDBFixture(t)
	st := openRetainedStore(t)
	f.req.Store = st
	if err := RecordRetained(st, Retained{Package: "x", Service: "y", Engine: "postgres", Path: f.retained(),
		DataDir: f.dataDir, CreatedAt: time.Now(), ExpiresAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if done := f.run(); done.Status != operation.StatusSucceeded {
		t.Fatalf("status = %s", done.Status)
	}
	found := false
	for _, a := range f.audits {
		if strings.HasPrefix(a, "update.database.retained.record ok=false") && strings.Contains(a, f.retained()) {
			found = true
		}
	}
	if !found {
		t.Fatalf("audits = %v", f.audits)
	}
}

type expireCase struct {
	name    string
	path    func(dir string) string // creates and returns the path
	expires time.Duration           // relative to now
	refused string
	removed bool
	gone    bool
}

func TestExpireRetained(t *testing.T) {
	now := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	good := func(dir string) string {
		p := filepath.Join(dir, "postgres.postgres16-202612201305")
		_ = os.MkdirAll(filepath.Join(p, "base"), 0o700)
		_ = os.WriteFile(filepath.Join(p, "base", "f"), []byte("x"), 0o600)
		return p
	}
	cases := []expireCase{
		{name: "expired", path: good, expires: -time.Hour, removed: true},
		{name: "not yet", path: good, expires: time.Hour},
		{name: "missing", path: func(dir string) string { return filepath.Join(dir, "postgres.postgres16-202612201305") }, expires: -time.Hour, gone: true},
		{name: "symlink", path: func(dir string) string {
			target := filepath.Join(dir, "elsewhere")
			_ = os.MkdirAll(target, 0o700)
			_ = os.WriteFile(filepath.Join(target, "keep"), []byte("x"), 0o600)
			p := filepath.Join(dir, "postgres.postgres16-202612201305")
			_ = os.Symlink(target, p)
			return p
		}, expires: -time.Hour, refused: "symbolic link"},
		{name: "bad name", path: func(dir string) string {
			p := filepath.Join(dir, "postgres-old")
			_ = os.MkdirAll(p, 0o700)
			return p
		}, expires: -time.Hour, refused: "does not match"},
		{name: "current data dir", path: func(dir string) string {
			p := filepath.Join(dir, "postgres")
			_ = os.MkdirAll(p, 0o700)
			return p
		}, expires: -time.Hour, refused: "current data directory"},
		{name: "not a sibling", path: func(dir string) string {
			p := filepath.Join(dir, "sub", "postgres.postgres16-202612201305")
			_ = os.MkdirAll(p, 0o700)
			return p
		}, expires: -time.Hour, refused: "not next to"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := openRetainedStore(t)
			dir := t.TempDir()
			path := c.path(dir)
			if err := RecordRetained(st, Retained{Package: "p", Service: "db", Engine: "postgres", OldMajor: 16, NewMajor: 17,
				DataDir: filepath.Join(dir, "postgres"), Path: path, CreatedAt: now.Add(-14 * 24 * time.Hour), ExpiresAt: now.Add(c.expires)}); err != nil {
				t.Fatal(err)
			}
			var audits []string
			n, err := ExpireRetained(st, now, func(action string, ok bool, detail string) { audits = append(audits, action+" "+detail) })
			if err != nil {
				t.Fatal(err)
			}
			_, statErr := os.Lstat(path)
			rows, _ := ListRetained(st)
			switch {
			case c.removed:
				if n != 1 || statErr == nil || len(rows) != 0 || len(audits) != 1 || !strings.HasPrefix(audits[0], AuditRetainedRemoved) {
					t.Fatalf("n=%d stat=%v rows=%d audits=%v", n, statErr, len(rows), audits)
				}
			case c.gone:
				if n != 0 || len(rows) != 0 || len(audits) != 1 || !strings.Contains(audits[0], "already gone") {
					t.Fatalf("n=%d rows=%d audits=%v", n, len(rows), audits)
				}
			case c.refused != "":
				if n != 0 || statErr != nil || len(rows) != 1 || len(audits) != 1 ||
					!strings.HasPrefix(audits[0], AuditRetainedRefused) || !strings.Contains(audits[0], c.refused) {
					t.Fatalf("n=%d stat=%v rows=%d audits=%v", n, statErr, len(rows), audits)
				}
				if c.name == "symlink" {
					if _, err := os.Stat(filepath.Join(dir, "elsewhere", "keep")); err != nil {
						t.Fatalf("symlink target touched: %v", err)
					}
				}
			default:
				if n != 0 || statErr != nil || len(rows) != 1 || len(audits) != 0 {
					t.Fatalf("n=%d stat=%v rows=%d audits=%v", n, statErr, len(rows), audits)
				}
			}
		})
	}
}
