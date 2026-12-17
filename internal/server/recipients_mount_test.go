package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeBodyIsBounded(t *testing.T) {
	big := `{"public_key":"` + strings.Repeat("a", maxJSONBody+10) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(big))
	var body struct {
		PublicKey string `json:"public_key"`
	}
	if err := decodeBody(req, &body); err == nil {
		t.Fatal("oversized body decoded")
	}
	small := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"public_key":"x"}`))
	if err := decodeBody(small, &body); err != nil || body.PublicKey != "x" {
		t.Fatalf("small body: %v", err)
	}
}

func TestExportAndAckRejectCookieWithoutCSRF(t *testing.T) {
	a := newEnforcedApp(t)
	rec := a.setup(t)
	cookie := cookieByName(rec, SessionCookieName)
	csrf := jsonField(t, rec, "csrf_token")
	for _, path := range []string{"/api/v1/backups/identity/export", "/api/v1/backups/identity/ack"} {
		got := a.do(http.MethodPost, path, `{"confirm":true}`, func(r *http.Request) { r.AddCookie(cookie) }).Code
		if got != http.StatusForbidden {
			t.Errorf("%s without CSRF = %d, want 403", path, got)
		}
	}
	code := a.do(http.MethodPost, "/api/v1/backups/identity/export", `{"confirm":true}`, func(r *http.Request) {
		r.AddCookie(cookie)
		r.Header.Set(CSRFHeader, csrf)
	}).Code
	if code == http.StatusForbidden || code == http.StatusUnauthorized {
		t.Errorf("export with CSRF rejected = %d", code)
	}
}
