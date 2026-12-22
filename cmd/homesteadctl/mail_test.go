package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMail(t *testing.T) {
	var sent []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			raw, _ := json.Marshal(body)
			sent = append(sent, string(raw))
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodDelete {
			_, _ = w.Write([]byte(`{"configured":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"configured":true,"host":"mail.example","port":587,"security":"starttls","username":"alerts","from":"a@home.example"}`))
	}))
	t.Cleanup(ts.Close)
	file := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(file, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := stdin
	stdin = func() io.Reader { return strings.NewReader("typed\n") }
	t.Cleanup(func() { stdin = before })
	account := " --host mail.example --username alerts --from a@home.example"
	for _, c := range []struct {
		args, want string
		code       int
	}{
		{"mail", "mail.example port 587 (starttls)", exitOK},
		{"mail set" + account + " --password-file " + file, "account   alerts", exitOK},
		{"mail set --port 587" + account + " --password-stdin", "from      a@home.example", exitOK},
		{"mail set" + account, "account   alerts", exitOK},
		{"mail set --host mail.example", "usage:", exitUsage},
		{"mail set" + account + " s3cret", "usage:", exitUsage},
		{"mail remove", "no mail server", exitOK},
		{"mail remove now", "usage:", exitUsage},
		{"mail send", "usage:", exitUsage},
	} {
		code, stdout, stderr := invoke(t, append([]string{"--server", ts.URL}, strings.Fields(c.args)...))
		if code != c.code || !strings.Contains(stdout+stderr, c.want) || strings.Contains(stdout, "s3cret") {
			t.Errorf("%s = %d, want %q\n%s%s", c.args, code, c.want, stdout, stderr)
		}
	}
	want := []string{`"password":"s3cret","port":465,"security":"tls"`, `"password":"typed","port":587,"security":"starttls"`, `"password":"","port":465`}
	if len(sent) != len(want) {
		t.Fatalf("sent %q", sent)
	}
	for i := range want {
		if !strings.Contains(sent[i], want[i]) {
			t.Errorf("sent %s, want %s", sent[i], want[i])
		}
	}
}
