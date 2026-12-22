package store

import (
	"bytes"
	"path/filepath"
	"testing"
)

// TestMigrationChainsExistingAuditRows rewinds the audit migration, adds
// unchained rows as an older daemon wrote them, and reopens.
func TestMigrationChainsExistingAuditRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DROP TABLE alert_devices`, `DROP INDEX operations_app`, `ALTER TABLE operations DROP COLUMN app`,
		`DROP TABLE audit_copy_state`,
		`ALTER TABLE audit_entries DROP COLUMN prev_hash`,
		`ALTER TABLE audit_entries DROP COLUMN hash`,
		`DELETE FROM schema_migrations WHERE version >= 64`,
		`INSERT INTO audit_entries (actor, action, outcome, detail, created_at) VALUES ('a', 'one', 'ok', 'd1', '2026-01-01T00:00:00Z')`,
		`INSERT INTO audit_entries (actor, action, outcome, detail, created_at) VALUES ('b', 'two', 'error', 'd2', '2026-01-01T00:00:01.5Z')`,
	} {
		if _, err := s.DB().Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	s.Close()

	s, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s.Close()
	rows, err := s.DB().Query(`SELECT prev_hash, hash FROM audit_entries ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	prev := make([]byte, AuditHashSize)
	want := [][5]string{{"2026-01-01T00:00:00Z", "a", "one", "ok", "d1"}, {"2026-01-01T00:00:01.5Z", "b", "two", "error", "d2"}}
	for i, w := range want {
		if !rows.Next() {
			t.Fatalf("row %d missing", i+1)
		}
		var p, h []byte
		if err := rows.Scan(&p, &h); err != nil {
			t.Fatal(err)
		}
		expect := AuditEntryHash(prev, int64(i+1), w[0], w[1], w[2], w[3], w[4])
		if !bytes.Equal(p, prev) || !bytes.Equal(h, expect) {
			t.Fatalf("row %d not chained", i+1)
		}
		prev = h
	}
}
