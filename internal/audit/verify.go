package audit

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"homestead/internal/store"
)

// Result is the outcome of recomputing the audit chain (S554, ADR-067).
type Result struct {
	Intact bool `json:"intact"`
	// Count is the number of entries checked.
	Count int `json:"count"`
	// Head is the hex hash of the newest entry, empty for an empty log.
	Head string `json:"head"`
	// BrokenAt is the id of the first entry that fails, or 0.
	BrokenAt int64  `json:"broken_at"`
	Reason   string `json:"reason"`
	// CopiedThrough is the id of the last entry copied to backup storage,
	// 0 when no copy was written yet.
	CopiedThrough int64 `json:"copied_through"`
}

// ReasonRewritten is the reason when the recorded backup copy head is no
// longer in the chain.
const ReasonRewritten = "the log was rewritten since the last backup copy"

// Verify recomputes every hash in id order and compares the recorded backup
// copy head with the chain. It never writes.
func (s *Service) Verify() (Result, error) {
	// The copy head is read first: the store has one connection, so no
	// other query can run while the rows below are open.
	head, haveCopy, err := s.CopyHead()
	if err != nil {
		return Result{}, err
	}
	rows, err := s.db.Query(`SELECT id, created_at, actor, action, outcome, detail, prev_hash, hash
		FROM audit_entries ORDER BY id`)
	if err != nil {
		return Result{}, fmt.Errorf("audit: verify: %w", err)
	}
	res := Result{Intact: true}
	prev := make([]byte, store.AuditHashSize)
	var atHead []byte
	for rows.Next() {
		var id int64
		var created, actor, action, outcome, detail string
		var storedPrev, storedHash []byte
		if err := rows.Scan(&id, &created, &actor, &action, &outcome, &detail, &storedPrev, &storedHash); err != nil {
			rows.Close()
			return Result{}, fmt.Errorf("audit: verify: %w", err)
		}
		res.Count++
		if res.Intact {
			want := store.AuditEntryHash(prev, id, created, actor, action, outcome, detail)
			switch {
			case len(storedHash) == 0:
				res.Intact, res.BrokenAt, res.Reason = false, id, fmt.Sprintf("entry %d has no hash", id)
			case !bytes.Equal(storedPrev, prev):
				res.Intact, res.BrokenAt, res.Reason = false, id, fmt.Sprintf("entry %d does not follow the entry before it: an entry was removed or changed", id)
			case !bytes.Equal(storedHash, want):
				res.Intact, res.BrokenAt, res.Reason = false, id, fmt.Sprintf("entry %d was changed after it was recorded", id)
			}
		}
		prev = append([]byte(nil), storedHash...)
		if len(prev) != store.AuditHashSize {
			prev = make([]byte, store.AuditHashSize)
		}
		if haveCopy && id == head.ID {
			atHead = prev
		}
		res.Head = hex.EncodeToString(storedHash)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Result{}, fmt.Errorf("audit: verify: %w", err)
	}
	rows.Close()
	if haveCopy && head.ID > 0 {
		res.CopiedThrough = head.ID
		if res.Intact && !bytes.Equal(atHead, head.Hash) {
			res.Intact, res.Reason = false, ReasonRewritten
		}
	}
	return res, nil
}

// CopyState is the last audit copy written to backup storage.
type CopyState struct {
	ID       int64
	Hash     []byte
	CopiedAt time.Time
	// LastError is why the latest attempt failed, empty after a success.
	LastError string
}

// CopyHead returns the last copied entry id and hash.
func (s *Service) CopyHead() (CopyState, bool, error) {
	var st CopyState
	var at string
	err := s.db.QueryRow(`SELECT last_id, last_hash, copied_at, last_error FROM audit_copy_state WHERE id = 1`).
		Scan(&st.ID, &st.Hash, &at, &st.LastError)
	if err == sql.ErrNoRows {
		return CopyState{}, false, nil
	}
	if err != nil {
		return CopyState{}, false, fmt.Errorf("audit: copy state: %w", err)
	}
	st.CopiedAt, _ = time.Parse(time.RFC3339Nano, at)
	return st, true, nil
}

// SetCopyHead records a successful copy through id.
func (s *Service) SetCopyHead(id int64, hash []byte, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO audit_copy_state (id, last_id, last_hash, copied_at, last_error)
		VALUES (1, ?, ?, ?, '')
		ON CONFLICT(id) DO UPDATE SET last_id = excluded.last_id, last_hash = excluded.last_hash,
		copied_at = excluded.copied_at, last_error = ''`, id, hash, at.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("audit: record copy: %w", err)
	}
	return nil
}

// SetCopyError records why the latest copy failed, keeping the head. With
// no head yet it stores a zero head.
func (s *Service) SetCopyError(msg string) error {
	_, err := s.db.Exec(`INSERT INTO audit_copy_state (id, last_id, last_hash, copied_at, last_error)
		VALUES (1, 0, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET last_error = excluded.last_error`,
		make([]byte, store.AuditHashSize), time.Now().UTC().Format(time.RFC3339Nano), msg)
	if err != nil {
		return fmt.Errorf("audit: record copy error: %w", err)
	}
	return nil
}

// ChainEntry is one entry as copied to backup storage.
type ChainEntry struct {
	ID       int64  `json:"id"`
	Time     string `json:"time"`
	Actor    string `json:"actor"`
	Action   string `json:"action"`
	Outcome  string `json:"outcome"`
	Detail   string `json:"detail"`
	PrevHash string `json:"prev_hash"`
	Hash     string `json:"hash"`
}

// ChainAfter returns the entries with id above after, oldest first.
func (s *Service) ChainAfter(after int64) ([]ChainEntry, error) {
	rows, err := s.db.Query(`SELECT id, created_at, actor, action, outcome, detail, prev_hash, hash
		FROM audit_entries WHERE id > ? ORDER BY id`, after)
	if err != nil {
		return nil, fmt.Errorf("audit: chain: %w", err)
	}
	defer rows.Close()
	var out []ChainEntry
	for rows.Next() {
		var e ChainEntry
		var p, h []byte
		if err := rows.Scan(&e.ID, &e.Time, &e.Actor, &e.Action, &e.Outcome, &e.Detail, &p, &h); err != nil {
			return nil, fmt.Errorf("audit: chain: %w", err)
		}
		e.PrevHash, e.Hash = hex.EncodeToString(p), hex.EncodeToString(h)
		out = append(out, e)
	}
	return out, rows.Err()
}
