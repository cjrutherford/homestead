package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"homestead/internal/docker"
)

// planFields names the top-level plan fields whose JSON differs.
func planFields(t *testing.T, a, b appPublicPlan) []string {
	t.Helper()
	var ma, mb map[string]json.RawMessage
	da, _ := json.Marshal(a)
	db, _ := json.Marshal(b)
	if err := json.Unmarshal(da, &ma); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(db, &mb); err != nil {
		t.Fatal(err)
	}
	return differingPlanFields(ma, mb)
}

// S522: a craft app (no sign-in, published by path) is planned before the
// install on the route the install creates. That plan must read like the
// one the setup's publish step builds after the install.
func TestAppPublicCraftPlanStableAcrossInstall(t *testing.T) {
	srv, st, _, _ := appPublicRig(t)
	set, _ := loadEdgeRoutes(st)
	for i := range set.Routes {
		if set.Routes[i].Dashboard {
			set.Routes[i].Tunnel = []docker.Hostname{"homestead.example.com"}
		}
	}
	if err := saveEdgeRoutes(st, set); err != nil {
		t.Fatal(err)
	}
	on := true
	req := appPublicRequest{Enabled: &on, BeforeInstall: true, Route: "photocraft.lan"}
	before, err := srv.appPublic.buildPlan(context.Background(), "photocraft", req)
	if err != nil {
		t.Fatal(err)
	}
	// What the install stores: a craft route at the app's path.
	installApp(t, st, "photocraft", docker.Route{Host: "photocraft.lan", Target: docker.Target{Host: "photocraft", Port: 8080},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal, CraftApp: "photocraft",
		Path: "/apps/photocraft/", StripPrefix: true})
	req.BeforeInstall = false
	after, err := srv.appPublic.buildPlan(context.Background(), "photocraft", req)
	if err != nil {
		t.Fatal(err)
	}
	if before.Digest != after.Digest {
		t.Fatalf("digest moved across the install; differing fields %v\nbefore %v\nafter  %v",
			planFields(t, before, after), before.Warnings, after.Warnings)
	}
}

// S522: a plan whose digest differs while the basis matches names the
// plan fields that differ.
func TestPlanChangedNamesDifferingFields(t *testing.T) {
	a := map[string]json.RawMessage{"warnings": json.RawMessage(`["a"]`), "coverage": json.RawMessage(`[]`), "digest": json.RawMessage(`"x"`)}
	b := map[string]json.RawMessage{"warnings": json.RawMessage(`["b"]`), "coverage": json.RawMessage(`[1]`), "digest": json.RawMessage(`"y"`),
		"connector_after": json.RawMessage(`["z"]`)}
	got := differingPlanFields(a, b)
	if len(got) != 2 || got[0] != "certificate coverage" || got[1] != "warnings" {
		t.Fatalf("fields = %v", got)
	}
}

// S522: with the basis equal, the refusal names the plan field that moved.
func TestPublishRefusalNamesMovedField(t *testing.T) {
	srv, st, cf, _ := appPublicRig(t)
	uninstallImmich(t, st)
	on := true
	req := appPublicRequest{Enabled: &on, BeforeInstall: true, Route: "immich.lan", Hostname: "immich.example.com"}
	plan, err := srv.appPublic.buildPlan(context.Background(), "immich", req)
	if err != nil {
		t.Fatal(err)
	}
	installHostApp(t, st, "immich", "server", 2283)
	cf.certHosts = append(cf.certHosts, "immich.example.com")
	req.BeforeInstall, req.Digest, req.Basis = false, plan.Digest, plan.basis()
	_, err = srv.appPublic.start(context.Background(), "immich", req, "owner")
	if !errors.Is(err, errPlanChanged) || !strings.Contains(err.Error(), "the plan changed (") {
		t.Fatalf("err = %v", err)
	}
	t.Log(err)
}
