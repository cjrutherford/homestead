package main

import (
	"encoding/json"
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
		if r.Method == http.MethodPut {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			raw, _ := json.Marshal(body)
			sent = append(sent, r.URL.Path+" "+string(raw))
		}
		_, _ = w.Write([]byte(`{"monitoring":` + map[bool]string{true: "true", false: "false"}[r.URL.Path == "/api/v1/me/alerts"] + `,
			"choices":[{"subject":"immich","title":"Immich","on":true},{"subject":"memos","title":"Memos","on":false}],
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
	if got := strings.Join(sent, "\n"); got != `/api/v1/me/alerts {"on":false,"subject":"memos"}`+"\n"+`/api/v1/people/4/alerts {"on":true,"subject":"immich"}` {
		t.Errorf("sent:\n%s", got)
	}
}
