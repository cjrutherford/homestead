package update

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"homestead/internal/catalog"
)

func init() {
	// Keep every apply test fast; individual tests override.
	healthTimeout = 200 * time.Millisecond
	stabilityWindow = 10 * time.Millisecond
	pollInterval = time.Millisecond
}

// scriptedPS stubs compose ps with one output per call; the last repeats.
func scriptedPS(t *testing.T, outputs ...string) {
	t.Helper()
	old := execCompose
	var mu sync.Mutex
	call := 0
	execCompose = func(_ context.Context, _, _ string, args ...string) (string, error) {
		if args[0] != "ps" {
			return "", errors.New("unexpected " + args[0])
		}
		mu.Lock()
		defer mu.Unlock()
		out := outputs[min(call, len(outputs)-1)]
		call++
		return out, nil
	}
	t.Cleanup(func() { execCompose = old })
}

func psLines(lines ...string) string { return strings.Join(lines, "\n") }

const (
	webRunning  = `{"Service":"web","State":"running"}`
	dbHealthy   = `{"Service":"db","State":"running","Health":"healthy"}`
	dbStarting  = `{"Service":"db","State":"running","Health":"starting"}`
	dbUnhealthy = `{"Service":"db","State":"running","Health":"unhealthy"}`
)

func TestVerifyHealthy(t *testing.T) {
	moves := []ServiceUpdate{{Service: "web"}}
	tests := []struct {
		name    string
		outputs []string
		wantErr string
	}{
		{"all running", []string{psLines(webRunning, dbHealthy)}, ""},
		{"waits through starting", []string{
			psLines(webRunning, dbStarting), psLines(webRunning, dbStarting), psLines(webRunning, dbHealthy)}, ""},
		{"restarts during stability window", []string{
			psLines(webRunning, dbHealthy), psLines(webRunning, `{"Service":"db","State":"restarting"}`)},
			"stability window"},
		{"unmoved dependent unhealthy", []string{psLines(webRunning, dbUnhealthy)}, "db=running/unhealthy"},
		{"moved service missing", []string{dbHealthy}, "web=missing"},
		{"exited fails fast", []string{psLines(webRunning, `{"Service":"db","State":"exited"}`)}, "db=exited"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scriptedPS(t, tt.outputs...)
			err := verifyHealthy(context.Background(), "dir", "demo", moves)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestPlanHoldsDatabaseMajor(t *testing.T) {
	db := func(image string, mut func(*catalog.Manifest)) catalog.Manifest {
		m := planManifest()
		m.Services = append(m.Services, catalog.Service{Name: "postgresql", Image: pin(image)})
		if mut != nil {
			mut(&m)
		}
		return m
	}
	base := map[string]string{"web": pin("example/web:2.1.0"), "worker": pin("example/worker:1.0.0")}
	running := func(pg string) map[string]string {
		r := map[string]string{"postgresql": pg}
		for k, v := range base {
			r[k] = v
		}
		return r
	}
	t.Run("registry 19 held to 16", func(t *testing.T) {
		plan, err := PlanUpdate(db("docker.io/library/postgres:16.1-alpine", nil),
			running("docker.io/library/postgres:16.0-alpine"),
			map[string][]string{"postgresql": {"19.0-alpine", "17.2-alpine", "16.4-alpine", "16.2-alpine", "16.1-alpine"}}, &fakeResolver{})
		if err != nil {
			t.Fatalf("PlanUpdate: %v", err)
		}
		if len(plan.Services) != 1 || !strings.HasSuffix(strings.Split(plan.Services[0].Target, "@")[0], "postgres:16.4-alpine") {
			t.Fatalf("services = %+v", plan.Services)
		}
		if len(plan.Warnings) != 0 {
			t.Fatalf("warnings = %v", plan.Warnings)
		}
	})
	t.Run("manifest major change refused", func(t *testing.T) {
		_, err := PlanUpdate(db("docker.io/library/postgres:17.0-alpine", nil),
			running("docker.io/library/postgres:16.4-alpine"), nil, &fakeResolver{})
		var refused *RefusedError
		if !errors.As(err, &refused) {
			t.Fatalf("err = %v, want RefusedError", err)
		}
		for _, want := range []string{"postgresql", "16.4-alpine", "17.0-alpine", "dump/restore or pg_upgrade", "does not do yet"} {
			if !strings.Contains(refused.Reason, want) {
				t.Fatalf("reason %q lacks %q", refused.Reason, want)
			}
		}
	})
	t.Run("unparseable current holds", func(t *testing.T) {
		plan, err := PlanUpdate(db("docker.io/library/postgres:16.1-alpine", nil),
			running("docker.io/library/postgres:latest"),
			map[string][]string{"postgresql": {"19.0-alpine", "16.4-alpine"}}, &fakeResolver{})
		if err != nil {
			t.Fatalf("PlanUpdate: %v", err)
		}
		if len(plan.Services) != 1 || plan.Services[0].Source != SourceManifest ||
			!strings.Contains(plan.Services[0].Target, "postgres:16.1-alpine") {
			t.Fatalf("services = %+v", plan.Services)
		}
	})
	t.Run("data marked database counts", func(t *testing.T) {
		m := db("example/store:17.0.0", func(m *catalog.Manifest) {
			m.Services[2].Data = []catalog.DataPath{{Target: "/data", Database: true}}
		})
		if _, err := PlanUpdate(m, running("example/store:16.0.0"), nil, &fakeResolver{}); err == nil {
			t.Fatal("database mount crossed a major")
		}
	})
	t.Run("non-database crosses major with warning", func(t *testing.T) {
		plan, err := PlanUpdate(db("docker.io/library/postgres:16.1-alpine", nil),
			map[string]string{"postgresql": pin("docker.io/library/postgres:16.1-alpine"), "web": "example/web:1.9.0", "worker": base["worker"]},
			nil, &fakeResolver{})
		if err != nil {
			t.Fatalf("PlanUpdate: %v", err)
		}
		if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "web") {
			t.Fatalf("warnings = %v", plan.Warnings)
		}
	})
}

func TestIsDatabaseService(t *testing.T) {
	m := catalog.Manifest{Database: &catalog.DatabaseBackup{Service: "app", Kind: catalog.DatabaseSQLite}}
	for image, want := range map[string]bool{
		"docker.io/library/postgres:16": true, "library/mariadb:11": true, "ghcr.io/immich-app/postgres:14": true,
		"tensorchord/pgvecto-rs-postgres:1": true, "example/web:1": false,
	} {
		if got := IsDatabaseService(m, catalog.Service{Name: "x", Image: image}); got != want {
			t.Errorf("%s = %v, want %v", image, got, want)
		}
	}
	if IsDatabaseService(m, catalog.Service{Name: "app", Image: "example/app:1"}) {
		t.Error("sqlite app counted as database server")
	}
	m.Database.Kind = catalog.DatabasePostgres
	if !IsDatabaseService(m, catalog.Service{Name: "app", Image: "example/app:1"}) {
		t.Error("manifest database service missed")
	}
}
