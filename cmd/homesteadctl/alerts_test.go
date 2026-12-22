package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAlerts(t *testing.T) {
	var sent []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/people" {
			_, _ = w.Write([]byte(`{"token_kept":true,"people":[{"id":4,"username":"sam"}]}`))
			return
		}
		if r.URL.Path == "/api/v1/me/alerts/test" {
			_, _ = w.Write([]byte(`{"results":[{"name":"Phone","error":""},{"name":"Laptop","error":"the push service answered 500"}]}`))
			return
		}
		if r.URL.Path == "/api/v1/me/alerts/email" {
			raw, _ := io.ReadAll(r.Body)
			sent = append(sent, "email "+string(raw))
		}
		if r.Method == http.MethodDelete {
			sent = append(sent, "DELETE "+r.URL.Path)
		}
		if r.Method == http.MethodPut {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			raw, _ := json.Marshal(body)
			sent = append(sent, r.URL.Path+" "+string(raw))
		}
		_, _ = w.Write([]byte(`{"monitoring":` + map[bool]string{true: "true", false: "false"}[r.URL.Path == "/api/v1/me/alerts"] + `,
			"choices":[{"subject":"immich","title":"Immich","on":true},{"subject":"memos","title":"Memos","on":false}],
			"devices":[{"id":5,"kind":"email","name":"Email to sam@home.example","created_at":"2026-12-22T12:00:00Z"},{"id":3,"kind":"push","name":"Phone","created_at":"2026-12-22T12:00:00Z","failed_at":"2026-12-22T14:00:00Z"}],
			"recent":[{"subject":"immich","title":"Immich","state":"unreachable","at":"2026-12-22T12:00:00Z"}]}`))
	}))
	t.Cleanup(ts.Close)
	for _, c := range []struct {
		args, want string
		code       int
	}{
		{"alerts", "on  immich", exitOK},
		{"alerts list", "Immich cannot be reached from outside the home", exitOK},
		{"alerts --person sam", "nothing is monitored", exitOK},
		{"alerts off memos", "off memos", exitOK},
		{"alerts on immich --person sam", "on  immich", exitOK},
		{"alerts list", "browser 3  Phone  not delivered since 2026-12-22T14:00:00Z", exitOK},
		{"alerts test", "Phone: sent\nLaptop: the push service answered 500", exitError},
		{"alerts remove 3", "browser 3", exitOK},
		{"alerts email", "email 5  Email to sam@home.example", exitOK},
		{"alerts email me@home.example", "email 5", exitOK},
		{"alerts email me@home.example --person sam", "usage:", exitUsage},
		{"alerts remove phone", "usage:", exitUsage},
		{"alerts test --person sam", "usage:", exitUsage},
		{"alerts --person ghost", "no person", exitError},
		{"alerts maybe immich", "usage:", exitUsage},
		{"alerts on", "usage:", exitUsage},
		{"alerts list --person", "usage:", exitUsage},
	} {
		code, stdout, stderr := invoke(t, append([]string{"--server", ts.URL}, strings.Fields(c.args)...))
		if code != c.code || !strings.Contains(stdout+stderr, c.want) {
			t.Errorf("%s = %d, want %q\n%s%s", c.args, code, c.want, stdout, stderr)
		}
	}
	if got := strings.Join(sent, "\n"); got != `/api/v1/me/alerts {"on":false,"subject":"memos"}`+"\n"+`/api/v1/people/4/alerts {"on":true,"subject":"immich"}`+"\nDELETE /api/v1/me/alerts/devices/3"+"\nemail {\"address\":\"\"}\nemail {\"address\":\"me@home.example\"}" {
		t.Errorf("sent:\n%s", got)
	}
}
