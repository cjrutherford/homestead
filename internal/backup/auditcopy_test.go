package backup

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"homestead/internal/audit"
	"homestead/internal/store"
)

func auditCopyService(t *testing.T) (*audit.Service, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return audit.New(st), st
}

func recordAudit(t *testing.T, svc *audit.Service, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := svc.Record(audit.Entry{Actor: "owner", Action: "test", Outcome: audit.OutcomeOK, Detail: "d"}); err != nil {
			t.Fatal(err)
		}
	}
}

func readLines(t *testing.T, data []byte) []audit.ChainEntry {
	t.Helper()
	var out []audit.ChainEntry
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e audit.ChainEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
		out = append(out, e)
	}
	return out
}

func TestCopyAuditWritesNewEntriesOnly(t *testing.T) {
	svc, _ := auditCopyService(t)
	dest := t.TempDir()
	recordAudit(t, svc, 3)
	copied, err := CopyAudit(svc, dest, nil, time.Now())
	if err != nil || copied == nil || copied.FirstID != 1 || copied.LastID != 3 {
		t.Fatalf("copy = %+v, %v", copied, err)
	}
	if filepath.Base(copied.Path) != "audit-1-3.jsonl" {
		t.Fatalf("path = %s", copied.Path)
	}
	data, _ := os.ReadFile(copied.Path)
	lines := readLines(t, data)
	if len(lines) != 3 || lines[0].PrevHash == "" || lines[2].Hash == "" {
		t.Fatalf("lines = %+v", lines)
	}
	head, ok, _ := svc.CopyHead()
	if !ok || head.ID != 3 || hexOf(head.Hash) != lines[2].Hash {
		t.Fatalf("head = %+v", head)
	}

	// Nothing new: nothing written.
	if c, err := CopyAudit(svc, dest, nil, time.Now()); err != nil || c != nil {
		t.Fatalf("idle copy = %+v, %v", c, err)
	}
	recordAudit(t, svc, 2)
	c, err := CopyAudit(svc, dest, nil, time.Now())
	if err != nil || c == nil || c.FirstID != 4 || c.LastID != 5 || filepath.Base(c.Path) != "audit-4-5.jsonl" {
		t.Fatalf("second copy = %+v, %v", c, err)
	}
	if res, _ := svc.Verify(); !res.Intact || res.CopiedThrough != 5 {
		t.Fatalf("verify = %+v", res)
	}
}

func hexOf(b []byte) string {
	const digits = "0123456789abcdef"
	var sb strings.Builder
	for _, c := range b {
		sb.WriteByte(digits[c>>4])
		sb.WriteByte(digits[c&15])
	}
	return sb.String()
}

func TestCopyAuditEncryptsToRecipients(t *testing.T) {
	svc, _ := auditCopyService(t)
	dest := t.TempDir()
	recordAudit(t, svc, 2)
	id, _ := age.GenerateX25519Identity()
	copied, err := CopyAudit(svc, dest, []age.Recipient{id.Recipient()}, time.Now())
	if err != nil || copied == nil {
		t.Fatal(err)
	}
	if filepath.Base(copied.Path) != "audit-1-2.jsonl.age" {
		t.Fatalf("path = %s", copied.Path)
	}
	raw, _ := os.ReadFile(copied.Path)
	if bytes.Contains(raw, []byte("owner")) {
		t.Fatal("file is not encrypted")
	}
	r, err := age.Decrypt(bytes.NewReader(raw), id)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := io.ReadAll(r)
	if lines := readLines(t, plain); len(lines) != 2 {
		t.Fatalf("lines = %d", len(lines))
	}
	if entries, _ := os.ReadDir(filepath.Join(dest, "audit")); len(entries) != 1 {
		t.Fatalf("left temp files: %v", entries)
	}
}

func TestCopyAuditFailureKeepsHead(t *testing.T) {
	svc, _ := auditCopyService(t)
	recordAudit(t, svc, 2)
	file := filepath.Join(t.TempDir(), "afile")
	_ = os.WriteFile(file, nil, 0o600)
	if _, err := CopyAudit(svc, file, nil, time.Now()); err == nil {
		t.Fatal("copy into a file path succeeded")
	}
	if _, ok, _ := svc.CopyHead(); ok {
		t.Fatal("head recorded after a failed copy")
	}
	c, err := CopyAudit(svc, t.TempDir(), nil, time.Now())
	if err != nil || c == nil || c.FirstID != 1 {
		t.Fatalf("retry = %+v, %v", c, err)
	}
}

func TestVerifyReportsRewriteAfterCopy(t *testing.T) {
	svc, st := auditCopyService(t)
	recordAudit(t, svc, 3)
	if _, err := CopyAudit(svc, t.TempDir(), nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`DELETE FROM audit_entries`); err != nil {
		t.Fatal(err)
	}
	recordAudit(t, svc, 3)
	res, _ := svc.Verify()
	if res.Intact || res.Reason != audit.ReasonRewritten {
		t.Fatalf("verify = %+v", res)
	}
}
