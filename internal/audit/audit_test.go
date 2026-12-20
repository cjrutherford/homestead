package audit

import (
	"encoding/hex"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"homestead/internal/store"
)

func openAuditStore(t *testing.T) *Service {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return New(s)
}

func TestRecordGetRoundTrip(t *testing.T) {
	svc := openAuditStore(t)
	entry, err := svc.Record(Entry{
		Actor:   "owner",
		Action:  "admin.login",
		Outcome: OutcomeOK,
		Detail:  "session minted",
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if entry.ID == 0 || entry.CreatedAt.IsZero() {
		t.Fatalf("entry = %+v", entry)
	}
	got, err := svc.Get(entry.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != entry {
		t.Fatalf("got = %+v, want %+v", got, entry)
	}
	if _, err := svc.Get(9999); err != ErrNotFound {
		t.Fatalf("missing = %v, want ErrNotFound", err)
	}
}

func TestRecordValidation(t *testing.T) {
	svc := openAuditStore(t)
	base := Entry{Actor: "owner", Action: "test.run", Outcome: OutcomeOK}
	for _, tc := range []struct {
		name   string
		mutate func(*Entry)
	}{
		{"empty actor", func(e *Entry) { e.Actor = "" }},
		{"empty action", func(e *Entry) { e.Action = "" }},
		{"bad outcome", func(e *Entry) { e.Outcome = "maybe" }},
		{"bad plan", func(e *Entry) { e.Plan = "{oops" }},
		{"reasonless override", func(e *Entry) { e.Override = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := base
			tc.mutate(&entry)
			if _, err := svc.Record(entry); err == nil {
				t.Fatal("accepted, want error")
			}
		})
	}
	override, err := svc.Record(Entry{
		Actor: "owner", Action: "route.expose", Outcome: OutcomeOK,
		Plan: `{"route": "media"}`, Override: true, OverrideReason: "demo override",
	})
	if err != nil {
		t.Fatalf("override: %v", err)
	}
	got, err := svc.Get(override.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !got.Override || got.OverrideReason != "demo override" || got.Plan != `{"route": "media"}` {
		t.Fatalf("got = %+v", got)
	}
}

func TestListNewestFirstAndClamped(t *testing.T) {
	svc := openAuditStore(t)
	for _, action := range []string{"a.one", "b.two", "c.three"} {
		if _, err := svc.Record(Entry{Actor: "owner", Action: action, Outcome: OutcomeOK}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	entries, err := svc.List(2)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 2 || entries[0].Action != "c.three" || entries[1].Action != "b.two" {
		t.Fatalf("list = %+v", entries)
	}
	entries, err = svc.List(0)
	if err != nil || len(entries) != 3 {
		t.Fatalf("default list = %v, %v", entries, err)
	}
	entries, err = svc.List(5000)
	if err != nil || len(entries) != 3 {
		t.Fatalf("clamped list = %v, %v", entries, err)
	}
}

func recordN(t *testing.T, svc *Service, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := svc.Record(Entry{Actor: "owner", Action: "test.action", Outcome: OutcomeOK, Detail: fmt.Sprintf("entry %d", i)}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
}

func TestVerifyChain(t *testing.T) {
	svc := openAuditStore(t)
	res, err := svc.Verify()
	if err != nil || !res.Intact || res.Count != 0 {
		t.Fatalf("empty = %+v, %v", res, err)
	}
	recordN(t, svc, 5)
	res, err = svc.Verify()
	if err != nil || !res.Intact || res.Count != 5 || len(res.Head) != 64 {
		t.Fatalf("verify = %+v, %v", res, err)
	}
}

func TestVerifyDetectsEditedDetail(t *testing.T) {
	svc := openAuditStore(t)
	recordN(t, svc, 5)
	if _, err := svc.db.Exec(`UPDATE audit_entries SET detail = 'forged' WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	res, _ := svc.Verify()
	if res.Intact || res.BrokenAt != 3 {
		t.Fatalf("verify = %+v, want broken at 3", res)
	}
}

func TestVerifyDetectsDeletedMiddleRow(t *testing.T) {
	svc := openAuditStore(t)
	recordN(t, svc, 5)
	if _, err := svc.db.Exec(`DELETE FROM audit_entries WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	res, _ := svc.Verify()
	if res.Intact || res.BrokenAt != 4 {
		t.Fatalf("verify = %+v, want broken at 4", res)
	}
}

func TestVerifyDetectsUnhashedRow(t *testing.T) {
	svc := openAuditStore(t)
	recordN(t, svc, 2)
	if _, err := svc.db.Exec(`INSERT INTO audit_entries (actor, action, outcome, created_at) VALUES ('x', 'y', 'ok', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if res, _ := svc.Verify(); res.Intact || res.BrokenAt != 3 {
		t.Fatalf("verify = %+v", res)
	}
}

func TestConcurrentRecordsStayChained(t *testing.T) {
	svc := openAuditStore(t)
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := svc.Record(Entry{Actor: "owner", Action: "test.parallel", Outcome: OutcomeOK, Detail: fmt.Sprint(i)}); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if res, _ := svc.Verify(); !res.Intact || res.Count != 30 {
		t.Fatalf("verify = %+v", res)
	}
}

func TestRecordTxChains(t *testing.T) {
	svc := openAuditStore(t)
	recordN(t, svc, 1)
	tx, err := svc.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordTx(tx, Entry{Actor: "owner", Action: "test.tx", Outcome: OutcomeOK}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if res, _ := svc.Verify(); !res.Intact || res.Count != 2 {
		t.Fatalf("verify = %+v", res)
	}
}

func TestVerifyRewrittenSinceCopy(t *testing.T) {
	svc := openAuditStore(t)
	recordN(t, svc, 4)
	chain, err := svc.ChainAfter(0)
	if err != nil || len(chain) != 4 {
		t.Fatalf("chain = %v, %v", chain, err)
	}
	hash, _ := hex.DecodeString(chain[3].Hash)
	if err := svc.SetCopyHead(4, hash, time.Now()); err != nil {
		t.Fatal(err)
	}
	if res, _ := svc.Verify(); !res.Intact || res.CopiedThrough != 4 {
		t.Fatalf("verify = %+v", res)
	}
	// Root rewrites the whole table consistently.
	if _, err := svc.db.Exec(`DELETE FROM audit_entries`); err != nil {
		t.Fatal(err)
	}
	recordN(t, svc, 4)
	res, _ := svc.Verify()
	if res.Intact || res.Reason != ReasonRewritten {
		t.Fatalf("verify = %+v, want rewrite", res)
	}
}
