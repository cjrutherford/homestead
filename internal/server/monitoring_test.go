package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homestead/internal/catalog"
	"homestead/internal/docker"
	"homestead/internal/doctor"
	"homestead/internal/monitor"
	"homestead/internal/store"
)

func monitoringRoutes(tunnel ...docker.Hostname) []docker.Route {
	return []docker.Route{
		{Host: "homestead.lan", Aliases: []docker.Hostname{"homestead.local"}, Dashboard: true, Tunnel: tunnel},
		{Host: "immich.lan", Aliases: []docker.Hostname{"immich.local"}, Target: docker.Target{Host: "server", Port: 2283}},
		{Host: "authentik.lan", Path: "/apps/auth/", Published: true, Target: docker.Target{Host: "server", Port: 9000}},
		{Host: "nextcloud.lan", Path: "/apps/nextcloud/", StripPrefix: true, Published: true, Target: docker.Target{Host: "nextcloud", Port: 80}},
		{Host: "uptime-kuma.lan", Aliases: []docker.Hostname{"uptime-kuma.local"}, Target: docker.Target{Host: "uptime-kuma", Port: 3001}},
	}
}

func targetsByKey(t *testing.T, installed map[string]bool, routes []docker.Route) map[string]monitor.Target {
	t.Helper()
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	list, err := monitorTargets(entries, func(n string) (bool, error) { return installed[n], nil }, routes)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 || list[0].Key != monitor.GroupKey {
		t.Fatalf("no group: %+v", list)
	}
	out := map[string]monitor.Target{}
	for _, m := range list {
		if _, twice := out[m.Key]; twice {
			t.Fatalf("key %s twice", m.Key)
		}
		out[m.Key] = m
	}
	return out
}

func TestMonitorTargets(t *testing.T) {
	installed := map[string]bool{"immich": true, "authentik": true, "nextcloud": true, "uptime-kuma": true, "memos": true}
	got := targetsByKey(t, installed, monitoringRoutes("home.example.com"))
	for key, want := range map[string][2]string{
		// The container name, not the service name: "server" is two apps.
		"app:immich":    {"http://immich-server:2283/", "immich.local"},
		"app:authentik": {"http://authentik-server:9000/apps/auth/", "homestead.local"},
		// The edge strips Nextcloud's prefix, so the probe asks for /.
		"app:nextcloud":    {"http://nextcloud-nextcloud:80/", "homestead.local"},
		"app:dashboard":    {"http://homestead-caddy/", "homestead.local"},
		"public:dashboard": {"https://home.example.com/", ""},
		"public:nextcloud": {"https://home.example.com/apps/nextcloud/", ""},
		"public:authentik": {"https://home.example.com/apps/auth/", ""},
	} {
		if m := got[key]; m.URL != want[0] || m.Host != want[1] || m.Type != "http" || len(m.Accept) == 0 {
			t.Errorf("%s = %+v, want %v", key, m, want)
		}
	}
	// Memos is installed without a route; Kuma does not watch itself.
	if len(got) != 8 {
		t.Errorf("targets = %v", got)
	}
}

func TestMonitorTargetsFollowPublishingAndRemoval(t *testing.T) {
	got := targetsByKey(t, map[string]bool{"immich": true}, monitoringRoutes())
	if len(got) != 3 || got["app:immich"].Key == "" || got["app:dashboard"].Key == "" {
		t.Fatalf("targets = %v", got)
	}
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	// Unreadable install state stops the run; it must not read as removed.
	if _, err := monitorTargets(entries, func(string) (bool, error) { return false, errors.New("locked") }, monitoringRoutes()); err == nil {
		t.Fatal("an unreadable install state was ignored")
	}
}

func monitoringServer(t *testing.T, run monitor.Runner) (*Server, *monitor.Service, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	mon := &monitor.Service{Store: st, Run: run, Now: time.Now,
		Installed: func() (bool, error) { return true, nil },
		Desired:   func() ([]monitor.Target, error) { return []monitor.Target{monitor.Group()}, nil }}
	srv := New("127.0.0.1:0")
	srv.MountMonitoring(st, mon)
	return srv, mon, st
}

func TestMonitoringPlanApproveAndAudit(t *testing.T) {
	answer := `{"ok":true,"version":"2.5.13","verified":true,"actions":[{"op":"add","key":"group","name":"Homestead"}],
		"monitors":[{"id":1,"key":"group","name":"Homestead","type":"group","active":true,"status":1}]}`
	srv, mon, st := monitoringServer(t, func(context.Context, string) (string, error) { return answer, nil })
	if checks := monitoringDoctorCheck(mon)(); checks != nil {
		t.Fatalf("Doctor speaks while monitoring is off: %+v", checks)
	}
	if rec := namesCall(t, srv, http.MethodPost, "/api/v1/monitoring/plan", map[string]any{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("plan without enabled = %d", rec.Code)
	}
	rec := namesCall(t, srv, http.MethodPost, "/api/v1/monitoring/plan", map[string]any{"enabled": true})
	var plan monitor.Plan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK || len(plan.Actions) != 1 {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body)
	}
	if rec = namesCall(t, srv, http.MethodPost, "/api/v1/monitoring/apply", map[string]any{"enabled": true, "digest": "old"}); rec.Code != http.StatusConflict {
		t.Fatalf("apply with an old digest = %d", rec.Code)
	}
	rec = namesCall(t, srv, http.MethodPost, "/api/v1/monitoring/apply", map[string]any{"enabled": true, "digest": plan.Digest})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body)
	}
	if rec = namesCall(t, srv, http.MethodGet, "/api/v1/monitoring", nil); !strings.Contains(rec.Body.String(), `"ref":"group"`) {
		t.Fatalf("status = %s", rec.Body)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT count(*) FROM audit_entries WHERE action = 'monitoring.enable'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit entries = %d, %v", n, err)
	}
	if checks := monitoringDoctorCheck(mon)(); len(checks) != 1 || checks[0].Status != doctor.StatusOK {
		t.Fatalf("doctor = %+v", checks)
	}
}

func TestMonitoringBlockedAndDoctorWarning(t *testing.T) {
	answer, runErr := `{"ok":true,"version":"9.9.9","verified":false,"actions":[{"op":"add","key":"group","name":"Homestead"}]}`, error(nil)
	srv, mon, _ := monitoringServer(t, func(context.Context, string) (string, error) { return answer, runErr })
	digest := func() string {
		p, err := mon.Plan(t.Context(), true)
		if err != nil {
			t.Fatal(err)
		}
		return p.Digest
	}
	runErr = errors.New("exit status 1")
	if rec := namesCall(t, srv, http.MethodPost, "/api/v1/monitoring/apply", map[string]any{"enabled": true, "digest": digest()}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("apply while Kuma is down = %d", rec.Code)
	}
	runErr = nil
	if rec := namesCall(t, srv, http.MethodPost, "/api/v1/monitoring/apply", map[string]any{"enabled": true, "digest": digest()}); rec.Code != http.StatusOK {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body)
	}
	if checks := monitoringDoctorCheck(mon)(); len(checks) != 1 || checks[0].Status != doctor.StatusWarn || !strings.Contains(checks[0].Detail, "9.9.9") {
		t.Fatalf("doctor = %+v", checks)
	}
}
