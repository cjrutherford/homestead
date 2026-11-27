package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homestead/internal/catalog"
	"homestead/internal/docker"
	"homestead/internal/operation"
	"homestead/internal/router"
	"homestead/internal/store"
)

// S519: an approved publish is the app's own change, so another app's
// publish must not stale it, while a change to what it depends on does.
func TestApprovedPublishSurvivesOtherAppPublishing(t *testing.T) {
	srv, st, _, _ := appPublicRig(t)
	installHostApp(t, st, "gitea", "gitea", 3000)
	moveGiteaStack(t)
	on := true
	req := appPublicRequest{Enabled: &on, Hostname: "immich.example.com", Route: "immich.lan"}
	approved, err := srv.appPublic.buildPlan(context.Background(), "immich", req)
	if err != nil {
		t.Fatal(err)
	}
	// App B publishes first, which changes the connector's ingress.
	other, err := srv.appPublic.buildPlan(context.Background(), "gitea", appPublicRequest{Enabled: &on, Hostname: "gitea.example.com", Route: "gitea.lan"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := srv.appPublic.start(context.Background(), "gitea", appPublicRequest{Enabled: &on, Hostname: "gitea.example.com", Route: "gitea.lan", Digest: other.Digest}, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if op, err := operation.NewRunner(st).Wait(context.Background(), id); err != nil || op.Status != operation.StatusSucceeded {
		t.Fatalf("other app publish: %s %v", op.Status, err)
	}
	now, err := srv.appPublic.buildPlan(context.Background(), "immich", req)
	if err != nil {
		t.Fatal(err)
	}
	if len(now.Before) == len(approved.Before) {
		t.Fatalf("the other publish did not change the ingress: %v", now.Before)
	}
	req.Digest, req.Basis = approved.Digest, approved.basis()
	if _, err := srv.appPublic.start(context.Background(), "immich", req, "owner"); err != nil {
		t.Fatalf("approved publish refused after another app published: %v", err)
	}
}

func TestApprovedPublishRefusedWhenTunnelChanges(t *testing.T) {
	srv, st, _, _ := appPublicRig(t)
	on := true
	req := appPublicRequest{Enabled: &on, Hostname: "immich.example.com", Route: "immich.lan"}
	approved, err := srv.appPublic.buildPlan(context.Background(), "immich", req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE tunnel_routes SET tunnel_id = 'tid2', tunnel_name = 'replaced'`); err != nil {
		t.Fatal(err)
	}
	req.Digest, req.Basis = approved.Digest, approved.basis()
	_, err = srv.appPublic.start(context.Background(), "immich", req, "owner")
	var changed *planChangedError
	if !errors.Is(err, errPlanChanged) || !errors.As(err, &changed) || !strings.Contains(changed.detail, "the tunnel changed from homestead (tid) to replaced (tid2)") {
		t.Fatalf("tunnel change: %v", err)
	}
}

func TestApprovedPublishRefusedWhenNameTaken(t *testing.T) {
	srv, st, _, _ := appPublicRig(t)
	installHostApp(t, st, "gitea", "gitea", 3000)
	on := true
	req := appPublicRequest{Enabled: &on, Hostname: "immich.example.com", Route: "immich.lan"}
	approved, err := srv.appPublic.buildPlan(context.Background(), "immich", req)
	if err != nil {
		t.Fatal(err)
	}
	// Another app now answers at immich.example.com.
	set, _ := loadEdgeRoutes(st)
	for i := range set.Routes {
		if set.Routes[i].Host == "gitea.lan" {
			set.Routes[i].Tunnel = []docker.Hostname{"immich.example.com"}
		}
	}
	if err := saveEdgeRoutes(st, set); err != nil {
		t.Fatal(err)
	}
	if err := router.RecordRoute(st, router.TunnelRoute{Hostname: "immich.example.com", TunnelID: "tid", Service: tunnelEntryService}, "homestead"); err != nil {
		t.Fatal(err)
	}
	req.Digest, req.Basis = approved.Digest, approved.basis()
	_, err = srv.appPublic.start(context.Background(), "immich", req, "owner")
	if err == nil || !strings.Contains(planErrorText(err).Error(), "immich.example.com is already a name of the edge route gitea.lan") {
		t.Fatalf("taken name: %v", err)
	}
}

func TestApprovedPathPublishRefusedWhenPathTaken(t *testing.T) {
	srv, st, _, _ := appPublicRig(t)
	setPath := func(host docker.Hostname, path string) {
		set, _ := loadEdgeRoutes(st)
		for i := range set.Routes {
			if set.Routes[i].Host == host {
				set.Routes[i].Path = path
			}
		}
		if err := saveEdgeRoutes(st, set); err != nil {
			t.Fatal(err)
		}
	}
	set, _ := loadEdgeRoutes(st)
	set.Routes[0].Dashboard, set.Routes[0].Tunnel = true, []docker.Hostname{"homestead.example.com"}
	if err := saveEdgeRoutes(st, set); err != nil {
		t.Fatal(err)
	}
	setPath("immich.lan", "/apps/immich/")
	on := true
	req := appPublicRequest{Enabled: &on}
	approved, err := srv.appPublic.buildPlan(context.Background(), "immich", req)
	if err != nil {
		t.Fatal(err)
	}
	installHostApp(t, st, "gitea", "gitea", 3000)
	setPath("gitea.lan", "/apps/immich/")
	req.Digest, req.Basis = approved.Digest, approved.basis()
	_, err = srv.appPublic.start(context.Background(), "immich", req, "owner")
	if err == nil || !strings.Contains(planErrorText(err).Error(), "/apps/immich/ is already used by another app's route gitea.lan") {
		t.Fatalf("taken path: %v", err)
	}
}

// moveGiteaStack gives the installed gitea a compose file and stubs the
// configure seam, so its publish can run.
func moveGiteaStack(t *testing.T) {
	t.Helper()
	dir := stackDirFor("gitea")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  gitea:\n    environment:\n      GITEA__server__ROOT_URL: http://gitea.lan/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := moveConfigure
	moveConfigure = func(plan catalog.ConfigPlan, dir, project string, st *store.Store, secrets catalog.SecretStore) (operation.Definition, error) {
		return operation.Definition{Type: "catalog.configure"}, nil
	}
	t.Cleanup(func() { moveConfigure = old })
}
