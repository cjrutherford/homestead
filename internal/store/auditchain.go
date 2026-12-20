package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"fmt"
)

// AuditHashSize is the byte length of an audit chain hash.
const AuditHashSize = sha256.Size

// AuditEntryHash returns SHA-256(prev || canonical entry) (ADR-067). The
// canonical entry is id (8 bytes, big endian) then time, actor, action,
// outcome and detail, each field prefixed with its length as 8 bytes big
// endian. time is the created_at text exactly as stored: RFC 3339, UTC,
// nanoseconds. The first entry chains from AuditHashSize zero bytes (pass
// nil prev).
func AuditEntryHash(prev []byte, id int64, createdAt, actor, action, outcome, detail string) []byte {
	if len(prev) == 0 {
		prev = make([]byte, AuditHashSize)
	}
	h := sha256.New()
	h.Write(prev)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], 8)
	h.Write(buf[:])
	binary.BigEndian.PutUint64(buf[:], uint64(id))
	h.Write(buf[:])
	for _, field := range []string{createdAt, actor, action, outcome, detail} {
		binary.BigEndian.PutUint64(buf[:], uint64(len(field)))
		h.Write(buf[:])
		h.Write([]byte(field))
	}
	return h.Sum(nil)
}

// chainExistingAudit hashes every audit row in id order. It proves nothing
// about edits made before the migration (ADR-067).
func chainExistingAudit(tx *sql.Tx) error {
	type row struct {
		id                                      int64
		created, actor, action, outcome, detail string
	}
	rows, err := tx.Query(`SELECT id, created_at, actor, action, outcome, detail FROM audit_entries ORDER BY id`)
	if err != nil {
		return fmt.Errorf("chain audit: %w", err)
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.created, &r.actor, &r.action, &r.outcome, &r.detail); err != nil {
			rows.Close()
			return fmt.Errorf("chain audit: %w", err)
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("chain audit: %w", err)
	}
	rows.Close()
	prev := make([]byte, AuditHashSize)
	for _, r := range all {
		hash := AuditEntryHash(prev, r.id, r.created, r.actor, r.action, r.outcome, r.detail)
		if _, err := tx.Exec(`UPDATE audit_entries SET prev_hash = ?, hash = ? WHERE id = ?`, prev, hash, r.id); err != nil {
			return fmt.Errorf("chain audit: %w", err)
		}
		prev = hash
	}
	return nil
}
