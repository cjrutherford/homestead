package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestNtfy(t *testing.T) {
	var sent []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			body, _ := io.ReadAll(r.Body)
			sent = append(sent, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(body)))
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"login":{"server":"https://ntfy.example","username":"homestead-owner","password":"pw1","topic":"alerts-x"},"alerts":{}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ready":true,"address":"https://ntfy.example","public":false,"iphone":true}`))
	}))
	t.Cleanup(ts.Close)
	for _, c := range []struct {
		args, want string
		code       int
	}{
		{"ntfy", "https://ntfy.example (home network only", exitOK},
		{"ntfy iphone on", "on, through ntfy.sh", exitOK},
		{"ntfy iphone", "usage:", exitUsage},
		{"ntfy iphone maybe", "usage:", exitUsage},
		{"alerts ntfy", "password  pw1\ntopic     alerts-x", exitOK},
		{"alerts ntfy now", "usage:", exitUsage},
		{"alerts ntfy --person sam", "usage:", exitUsage},
	} {
		code, stdout, stderr := invoke(t, append([]string{"--server", ts.URL}, strings.Fields(c.args)...))
		if code != c.code || !strings.Contains(stdout+stderr, c.want) {
			t.Errorf("%s = %d, want %q\n%s%s", c.args, code, c.want, stdout, stderr)
		}
	}
	if want := []string{`PUT /api/v1/ntfy {"iphone":true}`, `POST /api/v1/me/alerts/ntfy {}`}; !slices.Equal(sent, want) {
		t.Errorf("sent %q", sent)
	}
}
