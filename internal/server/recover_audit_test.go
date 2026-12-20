package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"homestead/internal/audit"
	"homestead/internal/auth"
	"homestead/internal/claim"
	"homestead/internal/store"
)

// S548 (G-2): recovery through the socket is audited, success and failure.
func TestRecoverIsAudited(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	claimSvc := claim.New(st)
	authSvc := auth.New(st, claimSvc)
	token, err := claimSvc.MintToken(claim.TokenTTL)
	if err != nil {
		t.Fatalf("MintToken: %v", err)
	}
	if err := claimSvc.Claim(token); err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if _, err := authSvc.SetupAdmin("owner", "long-enough-password"); err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}
	auditSvc := audit.New(st)
	srv := New("127.0.0.1:0")
	h := srv.handleRecover(authSvc, auditSvc)

	for _, tc := range []struct {
		body    string
		status  int
		outcome string
		want    string
	}{
		{`{"username":"owner","password":"recovered-password"}`, http.StatusOK, audit.OutcomeOK, `"owner" through the recovery socket`},
		{`{"username":"ghost","password":"recovered-password"}`, http.StatusNotFound, audit.OutcomeError, `"ghost" failed`},
	} {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admins/recover", strings.NewReader(tc.body)))
		if rec.Code != tc.status {
			t.Fatalf("status = %d, want %d", rec.Code, tc.status)
		}
		entries, err := auditSvc.List(1)
		if err != nil || len(entries) != 1 {
			t.Fatalf("List = %v, %v", entries, err)
		}
		e := entries[0]
		if e.Action != "admin.recover" || e.Outcome != tc.outcome || !strings.Contains(e.Detail, tc.want) {
			t.Fatalf("entry = %+v, want admin.recover %s containing %s", e, tc.outcome, tc.want)
		}
		if strings.Contains(e.Detail, "recovered-password") {
			t.Fatal("audit detail leaks the password")
		}
	}

	// A malformed body names no administrator and is not audited.
	before, _ := auditSvc.List(100)
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admins/recover", strings.NewReader(`{}`)))
	after, _ := auditSvc.List(100)
	if rec.Code != http.StatusBadRequest || len(after) != len(before) {
		t.Fatalf("malformed: status %d, entries %d -> %d", rec.Code, len(before), len(after))
	}
}
