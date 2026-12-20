package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func updatesStub(t *testing.T) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/updates":
			_, _ = w.Write([]byte(`[
				{"package":"jellyfin","installed":true,"plan":{"Package":"jellyfin",
					"Services":[{"Service":"jellyfin","Current":"jellyfin/jellyfin:12.1","Target":"jellyfin/jellyfin:12.2@sha256:abc","Source":"manifest"}],
					"Backup":true,"BackupWhy":"backup paths declared","Affected":["jellyfin"],"Warnings":[]}},
				{"package":"plain","installed":false,"plan":{"Package":"plain","Services":[],"Backup":false,"BackupWhy":"","Affected":[],"Warnings":[]}}
			]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/updates/jellyfin/apply":
			var body struct {
				Targets map[string]string `json:"targets"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Targets["jellyfin"] != "jellyfin/jellyfin:12.2@sha256:abc" {
				http.Error(w, "the image changed since you reviewed it; review the update again", http.StatusConflict)
				return
			}
			_, _ = w.Write([]byte(`{"id":13}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/updates/plain/apply":
			_, _ = w.Write([]byte(`{"id":0,"detail":"already current"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

func TestUpdatesList(t *testing.T) {
	url := updatesStub(t)
	code, stdout, _ := invoke(t, []string{"--server", url, "updates", "list"})
	if code != exitOK {
		t.Fatalf("exit = %d, want 0", code)
	}
	for _, want := range []string{
		"jellyfin updates:",
		"jellyfin/jellyfin:12.1 -> jellyfin/jellyfin:12.2",
		"backup required: backup paths declared",
		"plain not installed",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout missing %q:\n%s", want, stdout)
		}
	}
	if code, _, _ := invoke(t, []string{"--server", url, "updates"}); code != exitUsage {
		t.Fatalf("exit = %d, want usage", code)
	}
}

func TestUpdatesApply(t *testing.T) {
	url := updatesStub(t)
	code, stdout, _ := invoke(t, []string{"--server", url, "updates", "apply", "jellyfin", "--backup"})
	if code != exitOK {
		t.Fatalf("exit = %d, want 0", code)
	}
	if !strings.Contains(stdout, "operation: 13") {
		t.Fatalf("stdout = %q", stdout)
	}
	code, stdout, _ = invoke(t, []string{"--server", url, "updates", "apply", "plain"})
	if code != exitOK {
		t.Fatalf("exit = %d, want 0", code)
	}
	if !strings.Contains(stdout, "already current") {
		t.Fatalf("stdout = %q", stdout)
	}
	code, _, _ = invoke(t, []string{"--server", url, "updates", "apply"})
	if code != exitUsage {
		t.Fatalf("exit = %d, want usage", code)
	}
}

func TestUpdatesDatabaseMajorFlags(t *testing.T) {
	var queries, bodies []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/updates":
			queries = append(queries, r.URL.RawQuery)
			_, _ = w.Write([]byte(`[{"package":"paperless","installed":true,"plan":{"Services":[{"Service":"db","Current":"postgres:16-alpine","Target":"postgres:16.4-alpine"}],"DatabaseMajorsAvailable":[{"Service":"db","Current":"16-alpine","Offered":"18.0-alpine"}]}}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/updates/paperless/apply":
			raw, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(raw))
			_, _ = w.Write([]byte(`{"id":5}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	code, stdout, _ := invoke(t, []string{"--server", ts.URL, "updates", "list"})
	if code != exitOK || !strings.Contains(stdout, "database major available: db 16-alpine -> 18.0-alpine") {
		t.Fatalf("code = %d stdout = %q", code, stdout)
	}
	if code, _, _ := invoke(t, []string{"--server", ts.URL, "updates", "list", "--database-major", "paperless"}); code != exitOK {
		t.Fatalf("list --database-major exit = %d", code)
	}
	if code, _, _ := invoke(t, []string{"--server", ts.URL, "updates", "list", "--bogus"}); code != exitUsage {
		t.Fatalf("bogus flag exit = %d", code)
	}
	if code, _, _ := invoke(t, []string{"--server", ts.URL, "updates", "apply", "paperless", "--database-major"}); code != exitOK {
		t.Fatalf("apply --database-major exit = %d", code)
	}
	if code, _, _ := invoke(t, []string{"--server", ts.URL, "updates", "apply", "paperless"}); code != exitOK {
		t.Fatalf("apply exit = %d", code)
	}
	if len(queries) != 4 || queries[0] != "" || queries[1] != "database_major=paperless" || queries[2] != "database_major=paperless" || queries[3] != "" {
		t.Fatalf("queries = %q", queries)
	}
	if len(bodies) != 2 || !strings.Contains(bodies[0], `"database_major":true`) || strings.Contains(bodies[1], "database_major") {
		t.Fatalf("bodies = %q", bodies)
	}
}
