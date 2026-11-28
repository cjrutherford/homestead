package server

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homestead/internal/appsso"
	"homestead/internal/catalog"
	"homestead/internal/docker"
	"homestead/internal/sso"
)

// craftGateRig is a sign-in rig whose dashboard has a public name and
// whose Authentik path is published, so a path app can be gated publicly.
func craftGateRig(t *testing.T) (*ssoApp, catalog.Manifest, docker.Route) {
	t.Helper()
	a := appSignInRig(t)
	a.linkOwner(t)
	if _, err := a.st.DB().Exec(`INSERT INTO generated_fingerprints (stack, path, sha256, updated_at) VALUES ('photocraft', 'compose.yaml', 'x', ?)`,
		time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	oldCIDR := edgeSourceAddr
	edgeSourceAddr = func(context.Context) (string, error) { return "172.30.0.5/32", nil }
	t.Cleanup(func() { edgeSourceAddr = oldCIDR })
	old := signInSiteServed
	signInSiteServed = func(docker.RouteSet) (docker.Hostname, bool) { return "homestead.example.com", true }
	t.Cleanup(func() { signInSiteServed = old })
	set, err := loadEdgeRoutes(a.st)
	if err != nil {
		t.Fatal(err)
	}
	dash, err := BuildDashboardRoute(dashLAN, "")
	if err != nil {
		t.Fatal(err)
	}
	dash.Tunnel = []docker.Hostname{"homestead.example.com"}
	route := docker.Route{Host: "photocraft.lan", Target: docker.Target{Host: "photocraft", Port: 8080}, Exposure: docker.ExposureLocal,
		TLS: docker.TLSInternal, CraftApp: "photocraft", Path: "/apps/photocraft/", StripPrefix: true}
	set.Routes = append(set.Routes, dash, docker.Route{Host: "authentik.lan", Target: docker.Target{Host: "server", Port: 9000},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal, Path: "/apps/auth/", Published: true})
	if err := saveEdgeRoutes(a.st, set); err != nil {
		t.Fatal(err)
	}
	entries, err := catalog.Load(filepath.Join("..", "..", "catalog"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("photocraft")
	if err != nil {
		t.Fatal(err)
	}
	return a, m, route
}

// S523: the install plan offers a craft app's gate once a public name is
// reviewed with it, and not before.
func TestCraftInstallPlanOffersTheGateWithAPublicName(t *testing.T) {
	a, m, route := craftGateRig(t)
	install := catalog.InstallPlan{Package: "photocraft", Routes: []docker.Route{route}}
	if pv := a.srv.appSignIn.preview(m, install, ""); pv != nil {
		t.Fatalf("no public name: %+v", pv)
	}
	pv := a.srv.appSignIn.preview(m, install, "homestead.example.com")
	if pv == nil || !pv.Offered || pv.Plan == nil || pv.Plan.Gate == nil || !pv.Plan.Gate.TunnelOnly || pv.Plan.Gate.Canonical != "homestead.example.com" {
		t.Fatalf("preview = %+v", pv)
	}
}

// S523: the plan reviewed with the install is the plan the setup's sign-in
// step builds after the publish step has published the route.
func TestCraftGatePlanStableAcrossPublish(t *testing.T) {
	a, m, route := craftGateRig(t)
	pv := a.srv.appSignIn.preview(m, catalog.InstallPlan{Package: "photocraft", Routes: []docker.Route{route}}, "homestead.example.com")
	if pv == nil || pv.Plan == nil {
		t.Fatalf("preview = %+v", pv)
	}
	// What the install and then the publish step leave in the edge table.
	set, _ := loadEdgeRoutes(a.st)
	route.Published = true
	set.Routes = append(set.Routes, route)
	if err := saveEdgeRoutes(a.st, set); err != nil {
		t.Fatal(err)
	}
	in, err := a.srv.appSignIn.inputs("photocraft")
	if err != nil {
		t.Fatal(err)
	}
	live, err := appsso.BuildPlan(in, true)
	if err != nil {
		t.Fatal(err)
	}
	if live.Digest != pv.Plan.Digest {
		t.Fatalf("digest moved across the publish step:\nreviewed %+v\nlive     %+v", pv.Plan.Gate, live.Gate)
	}
}

// S523: a craft install with a public approval and a sign-in approval has
// the steps address, publish, sign-in, in that order.
func TestCraftInstallSetupStepsEndWithSignIn(t *testing.T) {
	a, m, route := craftGateRig(t)
	if err := a.srv.appSignIn.cfg.Secrets.SetSystem(sso.APITokenName, ssoToken); err != nil {
		t.Fatal(err)
	}
	plan := catalog.InstallPlan{Package: "photocraft", Routes: []docker.Route{route}}
	pv := a.srv.appSignIn.preview(m, plan, "homestead.example.com")
	if pv == nil || pv.Plan == nil {
		t.Fatalf("preview = %+v", pv)
	}
	rec, err := a.srv.appSetup.prepare(m, plan, setupApproval{
		Public: &setupPublicApproval{Route: "photocraft.lan", Hostname: "homestead.example.com", Digest: "pub"},
		SignIn: &setupDigest{Digest: pv.Plan.Digest},
	}, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if got := states(rec); got != "address:waiting publish:waiting sign-in:waiting" {
		t.Fatalf("steps = %s", got)
	}
}

// S523: without a kept token, or without a sign-in approval, the sign-in
// step is skipped with a reason that says the app answers 404 until it is on.
func TestCraftInstallSignInSkippedWithAReason(t *testing.T) {
	a, m, route := craftGateRig(t)
	plan := catalog.InstallPlan{Package: "photocraft", Routes: []docker.Route{route}}
	pub := &setupPublicApproval{Route: "photocraft.lan", Hostname: "homestead.example.com", Digest: "pub"}
	for name, approval := range map[string]setupApproval{
		"no approval": {Public: pub},
		"no token":    {Public: pub, SignIn: &setupDigest{Digest: "s"}},
	} {
		rec, err := a.srv.appSetup.prepare(m, plan, approval, "owner")
		if err != nil {
			t.Fatal(name, err)
		}
		step := rec.step(setupSignIn)
		if got := states(rec); got != "address:waiting publish:waiting sign-in:skipped" || step == nil ||
			!strings.Contains(step.Reason, "answers 404 on the internet until sign-in is on") || !strings.Contains(step.Reason, "homesteadctl apps sign-in apply photocraft") {
			t.Fatalf("%s: steps = %s, step = %+v", name, states(rec), step)
		}
	}
	// A craft app not published has no sign-in step at all.
	rec, err := a.srv.appSetup.prepare(m, plan, setupApproval{}, "owner")
	if err != nil || rec.step(setupSignIn) != nil {
		t.Fatalf("unpublished: %v %v", err, states(rec))
	}
}
