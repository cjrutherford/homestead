package backup

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"filippo.io/age"

	"homestead/internal/audit"
)

// AuditCopy describes one written audit copy file.
type AuditCopy struct {
	Path    string
	FirstID int64
	LastID  int64
	Count   int
}

// CopyAudit writes the audit entries added since the last copy to
// <destRoot>/audit/audit-<first>-<last>.jsonl (JSON Lines), encrypted to
// recipients as .jsonl.age when there are any (ADR-067). It records the new
// head only after the file is in place, so a failure leaves the head alone
// and the next run copies the same entries again. With nothing new it
// writes nothing and returns nil. The copies are for comparison only:
// nothing restores from them.
func CopyAudit(svc *audit.Service, destRoot string, recipients []age.Recipient, now time.Time) (*AuditCopy, error) {
	head, ok, err := svc.CopyHead()
	if err != nil {
		return nil, err
	}
	var after int64
	if ok {
		after = head.ID
	}
	entries, err := svc.ChainAfter(after)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			return nil, fmt.Errorf("backup: audit copy: %w", err)
		}
	}
	first, last := entries[0], entries[len(entries)-1]
	dir := filepath.Join(destRoot, "audit")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("backup: audit copy: %w", err)
	}
	name := fmt.Sprintf("audit-%d-%d.jsonl", first.ID, last.ID)
	if len(recipients) > 0 {
		name += ".age"
	}
	path := filepath.Join(dir, name)
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", name, now.UnixNano()))
	if len(recipients) > 0 {
		err = encryptBytes(tmp, buf.Bytes(), recipients)
	} else {
		err = os.WriteFile(tmp, buf.Bytes(), 0o600)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("backup: audit copy: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("backup: audit copy: %w", err)
	}
	lastHash, err := hex.DecodeString(last.Hash)
	if err != nil {
		return nil, fmt.Errorf("backup: audit copy: %w", err)
	}
	if err := svc.SetCopyHead(last.ID, lastHash, now); err != nil {
		return nil, err
	}
	return &AuditCopy{Path: path, FirstID: first.ID, LastID: last.ID, Count: len(entries)}, nil
}
