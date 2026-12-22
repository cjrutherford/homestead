package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMonitoring(t *testing.T) {
	const status = `{"enabled":true,"installed":true,"kuma_version":"2.5.13","verified":true,"pending":[],"synced_at":"2026-12-22T12:00:00Z",
		"monitors":[{"ref":"app:immich","name":"Immich","type":"http","managed":true,"status":"down","message":"timeout","since":"2026-12-22T11:00:00Z"},
		{"ref":"kuma:3","name":"Router","type":"ping","managed":false,"status":"up","since":"2026-12-22T10:00:00Z"}]}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/monitoring":
			_, _ = w.Write([]byte(status))
		case "POST /api/v1/monitoring/plan":
			if body["enabled"] == false {
				_, _ = w.Write([]byte(`{"enabled":false,"blockers":["Not now."],"digest":"off1"}`))
				return
			}
			_, _ = w.Write([]byte(`{"enabled":true,"changes":["Homestead adds the monitors below."],"actions":[{"op":"add","key":"app:immich","name":"Immich"},{"op":"add","key":"health:disk","name":"Disk space"}],
				"monitors":[{"key":"app:immich","name":"Immich","type":"http","url":"http://immich-server:2283/"},{"key":"health:disk","name":"Disk space","type":"push"}],"digest":"d1g"}`))
		case "POST /api/v1/monitoring/apply":
			if body["digest"] != "d1g" || body["enabled"] != true {
				http.Error(w, "the plan changed since it was reviewed; review it again", http.StatusConflict)
				return
			}
			_, _ = w.Write([]byte(status))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	for _, c := range []struct {
		args string
		code int
		want []string
	}{
		{"monitoring", exitOK, []string{"automatic monitors: on", "down        Immich", "timeout", "Router (yours)"}},
		{"monitoring status", exitOK, []string{"Uptime Kuma 2.5.13"}},
		{"monitoring plan --on", exitOK, []string{"add: Immich http://immich-server:2283/", "add: Disk space (measured by Homestead)", "monitoring apply --on --digest d1g"}},
		{"monitoring plan --off", exitOK, []string{"blocked: Not now."}},
		{"monitoring apply --on --digest d1g", exitOK, []string{"automatic monitors: on"}},
		{"monitoring apply --on --digest old", exitError, []string{"review it again"}},
		{"monitoring apply --on", exitUsage, []string{"usage:"}},
		{"monitoring plan", exitUsage, []string{"usage:"}},
		{"monitoring plan --maybe", exitUsage, []string{"unknown argument"}},
	} {
		code, stdout, stderr := invoke(t, append([]string{"--server", ts.URL}, strings.Fields(c.args)...))
		for _, want := range c.want {
			if code != c.code || !strings.Contains(stdout+stderr, want) {
				t.Errorf("%s = %d, want %q\n%s%s", c.args, code, want, stdout, stderr)
			}
		}
	}
}
