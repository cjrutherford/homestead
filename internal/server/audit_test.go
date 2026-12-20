package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homestead/internal/audit"
	"homestead/internal/auth"
	"homestead/internal/claim"
	"homestead/internal/doctor"
	"homestead/internal/store"
)

func auditServer(t *testing.T) (*Server, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	claimSvc := claim.New(st)
	authSvc := auth.New(st, claimSvc)
	srv := New("127.0.0.1:0")
	srv.MountClaim(claimSvc)
	srv.MountAuth(authSvc, audit.New(st))
	srv.MountAudit(audit.New(st))
	srv.MountSessionBoundary(authSvc, claimSvc, audit.New(st))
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
	// A service-level login: it mints a session without writing the
	// audit entries these tests count.
	session, err := authSvc.Login("owner", "long-enough-password")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	return srv, session.Token
}

func doAudit(t *testing.T, srv *Server, token, method, target, payload string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestAuditListEmpty(t *testing.T) {
	srv, tok := auditServer(t)
	rec := doAudit(t, srv, tok, http.MethodGet, "/api/v1/audit", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("body = %s, want []", rec.Body.String())
	}
}

func TestLoginAttemptsAudited(t *testing.T) {
	srv, tok := auditServer(t)
	rec := doAudit(t, srv, tok, http.MethodPost, "/api/v1/sessions",
		`{"username":"owner","password":"long-enough-password"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200", rec.Code)
	}
	rec = doAudit(t, srv, tok, http.MethodPost, "/api/v1/sessions",
		`{"username":"owner","password":"wrong-password-here"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("login status = %d, want 401", rec.Code)
	}
	rec = doAudit(t, srv, tok, http.MethodGet, "/api/v1/audit", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("audit status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"action":"admin.login"`) {
		t.Fatalf("body missing login entries: %s", body)
	}
	if !strings.Contains(body, `"outcome":"ok"`) || !strings.Contains(body, `"outcome":"error"`) {
		t.Fatalf("body missing both outcomes: %s", body)
	}
	if strings.Contains(body, "long-enough-password") || strings.Contains(body, "wrong-password") {
		t.Fatalf("body leaks passwords: %s", body)
	}
}

func TestAuditLimitValidation(t *testing.T) {
	srv, tok := auditServer(t)
	rec := doAudit(t, srv, tok, http.MethodGet, "/api/v1/audit?limit=bogus", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET status = %d, want 400", rec.Code)
	}
	rec = doAudit(t, srv, tok, http.MethodGet, "/api/v1/audit?limit=10", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
}

func TestAuditVerifyRoute(t *testing.T) {
	srv, tok := auditServer(t)
	rec := doAudit(t, srv, "", http.MethodGet, "/api/v1/audit/verify", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", rec.Code)
	}
	rec = doAudit(t, srv, tok, http.MethodGet, "/api/v1/audit/verify", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	var res audit.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !res.Intact {
		t.Fatalf("result = %+v, %v (%s)", res, err, rec.Body)
	}
}

func TestAuditChainDoctorCheck(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := audit.New(st)
	if _, err := svc.Record(audit.Entry{Actor: "a", Action: "x", Outcome: audit.OutcomeOK}); err != nil {
		t.Fatal(err)
	}
	check := auditChainDoctorCheck(svc)
	if got := check(); len(got) != 1 || got[0].Status != doctor.StatusOK {
		t.Fatalf("intact = %+v", got)
	}
	if _, err := st.DB().Exec(`UPDATE audit_entries SET detail = 'forged'`); err != nil {
		t.Fatal(err)
	}
	got := check()
	if got[0].Status != doctor.StatusWarn || !strings.Contains(got[0].Detail, "not intact") {
		t.Fatalf("broken = %+v", got)
	}
}

func TestRunAuditCopyFailureIsAWarningNotAFailure(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := audit.New(st)
	if _, err := svc.Record(audit.Entry{Actor: "a", Action: "x", Outcome: audit.OutcomeOK}); err != nil {
		t.Fatal(err)
	}
	// No identity can be made without a key store that holds it.
	keys := &failingKeys{}
	if err := runAuditCopy(st, svc, t.TempDir(), keys, time.Now); err != nil {
		t.Fatalf("runAuditCopy = %v, want nil (warning only)", err)
	}
	head, ok, _ := svc.CopyHead()
	if !ok || head.LastError == "" || head.ID != 0 {
		t.Fatalf("head = %+v, %v", head, ok)
	}
	got := auditChainDoctorCheck(svc)()
	if got[0].Status != doctor.StatusWarn {
		t.Fatalf("doctor = %+v", got)
	}
	entries, _ := svc.List(5)
	if entries[0].Action != "backup.audit.copy" || entries[0].Outcome != audit.OutcomeError {
		t.Fatalf("entry = %+v", entries[0])
	}
}

type failingKeys struct{}

func (failingKeys) Get(string) (string, error) { return "", errors.New("secret store unavailable") }
func (failingKeys) SetSystem(string, string) error {
	return errors.New("secret store unavailable")
}
