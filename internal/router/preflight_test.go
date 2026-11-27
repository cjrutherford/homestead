package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	pfAccount = "abcd0000000000000000000000000001"
	pfToken   = "test-token-not-real"
)

// pfCloudflare is a fake Cloudflare for the preflight: switches shape
// the token type and which permissions are missing.
type pfCloudflare struct {
	userVerify, accountVerify bool
	denyTunnel, denySSL       bool
	denyZone, denyDNS         bool
}

func (f pfCloudflare) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "result": result})
		}
		deny := func(status, code int, msg string) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []any{map[string]any{"code": code, "message": msg}}})
		}
		path := r.URL.Path
		switch {
		case path == "/user/tokens/verify":
			if f.userVerify {
				ok(map[string]any{"status": "active"})
			} else {
				deny(401, 1000, "Invalid API Token")
			}
		case path == "/accounts/"+pfAccount+"/tokens/verify":
			if f.accountVerify {
				ok(map[string]any{"status": "active"})
			} else {
				deny(401, 1000, "Invalid API Token")
			}
		case path == "/zones":
			if f.denyZone {
				deny(403, 10000, "Authentication error")
				return
			}
			ok([]any{map[string]any{"id": "zone1", "name": r.URL.Query().Get("name"), "account": map[string]any{"id": pfAccount}}})
		case path == "/zones/zone1/dns_records":
			if f.denyDNS {
				deny(403, 10000, "Authentication error")
				return
			}
			ok([]any{})
		case strings.HasPrefix(path, "/zones/zone1/ssl/"):
			if f.denySSL {
				deny(403, 10000, "Authentication error")
				return
			}
			ok([]any{})
		case path == "/accounts/"+pfAccount+"/cfd_tunnel":
			if f.denyTunnel {
				deny(403, 10000, "Authentication error")
				return
			}
			ok([]any{})
		default:
			deny(404, 7003, "no route")
		}
	})
}

func runPreflight(t *testing.T, f pfCloudflare) Preflight {
	t.Helper()
	server := httptest.NewServer(f.handler())
	t.Cleanup(server.Close)
	client, err := NewTunnelClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return client.TokenPreflight(context.Background(), pfToken, "homestead.example.com")
}

func check(t *testing.T, p Preflight, name string) PreflightCheck {
	t.Helper()
	for _, c := range p.Checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no %s check in %+v", name, p.Checks)
	return PreflightCheck{}
}

func TestPreflightUserToken(t *testing.T) {
	p := runPreflight(t, pfCloudflare{userVerify: true})
	if p.TokenType != "user" || len(p.Blocking()) != 0 || len(p.Warnings()) != 0 {
		t.Fatalf("preflight = %+v", p)
	}
	for _, name := range []string{"token", "zone", "dns", "tunnel", "ssl"} {
		if got := check(t, p, name).Status; got != PreflightOK {
			t.Fatalf("%s = %s", name, got)
		}
	}
}

func TestPreflightAccountTokenIsNotRejected(t *testing.T) {
	// The user verify answers 401 for an account-owned token.
	p := runPreflight(t, pfCloudflare{accountVerify: true})
	if p.TokenType != "account" {
		t.Fatalf("token type = %q", p.TokenType)
	}
	if got := check(t, p, "token"); got.Status != PreflightOK || !strings.Contains(got.Detail, "account token") {
		t.Fatalf("token check = %+v", got)
	}
	if len(p.Blocking()) != 0 {
		t.Fatalf("blocking = %+v", p.Blocking())
	}
}

func TestPreflightMissingTunnelPermission(t *testing.T) {
	p := runPreflight(t, pfCloudflare{accountVerify: true, denyTunnel: true})
	blocking := p.Blocking()
	if len(blocking) != 1 || blocking[0].Name != "tunnel" || blocking[0].Permission != "Account → Cloudflare Tunnel → Edit" {
		t.Fatalf("blocking = %+v", blocking)
	}
	if !strings.Contains(blocking[0].Detail, "not scoped to this account") {
		t.Fatalf("detail = %q", blocking[0].Detail)
	}
}

func TestPreflightSSLDeniedIsOnlyAWarning(t *testing.T) {
	p := runPreflight(t, pfCloudflare{userVerify: true, denySSL: true})
	if len(p.Blocking()) != 0 {
		t.Fatalf("SSL must not block: %+v", p.Blocking())
	}
	warnings := p.Warnings()
	if len(warnings) != 1 || !strings.Contains(warnings[0], "SSL and Certificates") {
		t.Fatalf("warnings = %v", warnings)
	}
	if !check(t, p, "ssl").Optional {
		t.Fatal("ssl check should be optional")
	}
}

func TestPreflightZoneDeniedAndUnreachable(t *testing.T) {
	p := runPreflight(t, pfCloudflare{denyZone: true})
	if got := check(t, p, "zone"); got.Status != PreflightMissing || got.Permission != "Zone → Zone → Read" {
		t.Fatalf("zone = %+v", got)
	}
	if got := check(t, p, "token"); got.Status != PreflightMissing {
		t.Fatalf("token = %+v", got)
	}
	if got := check(t, p, "tunnel").Status; got != PreflightUnknown {
		t.Fatalf("tunnel = %s, want unknown without an account", got)
	}
}

func TestApplyErrorNamesTheCategory(t *testing.T) {
	server := httptest.NewServer(pfCloudflare{denyTunnel: true, denyDNS: true}.handler())
	t.Cleanup(server.Close)
	client, _ := NewTunnelClient(server.URL)
	var err error
	err = client.call(context.Background(), pfToken, http.MethodGet, "/accounts/"+pfAccount+"/cfd_tunnel", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Account → Cloudflare Tunnel → Edit") || !strings.Contains(err.Error(), "Authentication error") {
		t.Fatalf("err = %v", err)
	}
	err = client.call(context.Background(), pfToken, http.MethodGet, "/zones/zone1/dns_records", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "DNS") || !strings.Contains(err.Error(), "Zone → DNS → Edit") {
		t.Fatalf("err = %v", err)
	}
}
