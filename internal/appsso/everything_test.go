package appsso

import (
	"strings"
	"testing"

	"homestead/internal/catalog"
	"homestead/internal/docker"
)

// TestTasksSignInUsesTheBridgesOwnRoutes: the Tasks bridge is its own OIDC
// client (ADR-053, ADR-057). Path apps already carry their path in the
// origin, so the redirect URI is exactly the one the bridge computes from
// its base path: <origin>/apps/tasks/_homestead/callback.
func TestTasksSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("tasks")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/tasks/", Target: docker.Target{Host: "tasks", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	uris := a.RedirectURIs(origins)
	if len(uris) == 0 || uris[0] != "https://homestead.lan/apps/tasks/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/tasks/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
	env := a.(envOIDC).Env(Settings{Issuer: "https://auth.example/application/o/tasks/", ClientID: "cid", ClientSecret: "never-in-env"})
	if env["HOMESTEAD_EVERYTHING_OIDC_ISSUER"] != "https://auth.example/application/o/tasks/" || env["HOMESTEAD_EVERYTHING_OIDC_CLIENT_ID"] != "cid" {
		t.Fatalf("env = %v", env)
	}
	for k, v := range env {
		if strings.Contains(v, "never-in-env") {
			t.Errorf("the client secret reached the environment as %s", k)
		}
	}
}

// S369: the second Everything app signs in through the same generic adapter,
// at its own path.
func TestProjectsSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("projects")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/projects/", Target: docker.Target{Host: "projects", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/projects/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/projects/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S370: Records signs in through the same generic adapter,
// at its own path.
func TestRecordsSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("records")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/records/", Target: docker.Target{Host: "records", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/records/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/records/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S371: Notes signs in through the same generic adapter,
// at its own path.
func TestNotesSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("notes")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/notes/", Target: docker.Target{Host: "notes", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/notes/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/notes/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S372: Contacts signs in through the same generic adapter,
// at its own path.
func TestContactsSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("contacts")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/contacts/", Target: docker.Target{Host: "contacts", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/contacts/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/contacts/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S373: Inventory signs in through the same generic adapter, at its own path.
func TestInventorySignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("inventory")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/inventory/", Target: docker.Target{Host: "inventory", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/inventory/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/inventory/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S374: TimeTracking signs in through the same generic adapter, at its own path.
func TestTimeTrackingSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("time-tracking")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/time-tracking/", Target: docker.Target{Host: "time-tracking", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/time-tracking/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/time-tracking/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S375: Circuits signs in through the same generic adapter, at its own path.
func TestCircuitsSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("circuits")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/circuits/", Target: docker.Target{Host: "circuits", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/circuits/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/circuits/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S376: Parametric signs in through the same generic adapter, at its own path.
func TestParametricSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("parametric")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/parametric/", Target: docker.Target{Host: "parametric", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/parametric/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/parametric/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S377: 3D signs in through the same generic adapter, at its own path.
func TestThreeDSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("three-d")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/three-d/", Target: docker.Target{Host: "three-d", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/three-d/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/three-d/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S378: Solitaire signs in through the same generic adapter, at its own path.
func TestSolitaireSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("solitaire")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/solitaire/", Target: docker.Target{Host: "solitaire", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/solitaire/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/solitaire/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S379: Sudoku signs in through the same generic adapter, at its own path.
func TestSudokuSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("sudoku")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/sudoku/", Target: docker.Target{Host: "sudoku", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/sudoku/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/sudoku/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S380: Expenses signs in through the same generic adapter, at its own path.
func TestExpenseSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("expense")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/expense/", Target: docker.Target{Host: "expense", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/expense/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/expense/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S436: API Client signs in through the same generic adapter, at its own path.
func TestAPIClientSignInUsesTheBridgesOwnRoutes(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("api-client")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	r := docker.Route{Host: "homestead.lan", Path: "/apps/api-client/", Target: docker.Target{Host: "api-client", Port: 8081},
		Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	origins := Origins([]docker.Route{r})
	if uris := a.RedirectURIs(origins); len(uris) == 0 || uris[0] != "https://homestead.lan/apps/api-client/_homestead/callback" {
		t.Fatalf("redirect URIs = %v", uris)
	}
	if got := a.SignInURL(origins[0]); got != "https://homestead.lan/apps/api-client/_homestead/login" {
		t.Fatalf("sign-in URL = %s", got)
	}
}

// S560: an Everything app builds its origin and sign-in return on the
// address its browser is actually on: the public name once published (the
// local names redirect there), else the .local name (ADR-039).
func TestEverythingAppURLFollowsPublicAddress(t *testing.T) {
	entries, err := catalog.Load("../../catalog")
	if err != nil {
		t.Fatal(err)
	}
	m, err := entries.Get("sudoku")
	if err != nil {
		t.Fatal(err)
	}
	a, err := AdapterFor(*m.SSO.OIDC)
	if err != nil {
		t.Fatal(err)
	}
	route := docker.Route{Host: "homestead.lan", Aliases: []docker.Hostname{"homestead.local"}, Path: "/apps/sudoku/",
		Target: docker.Target{Host: "sudoku", Port: 8081}, Exposure: docker.ExposureLocal, TLS: docker.TLSInternal}
	cases := []struct {
		name   string
		tunnel []docker.Hostname
		want   string
	}{
		{"unpublished", nil, "https://homestead.local/apps/sudoku"},
		{"published", []docker.Hostname{"home.example.com"}, "https://home.example.com/apps/sudoku"},
	}
	for _, c := range cases {
		r := route
		r.Tunnel = c.tunnel
		origins := Origins([]docker.Route{r})
		app := PrimaryOrigin(origins)
		if app != c.want {
			t.Fatalf("%s: app url = %s, want %s", c.name, app, c.want)
		}
		env := a.(envOIDC).Env(Settings{Issuer: "https://auth.example/application/o/x/", ClientID: "cid", AppURL: app})
		origin := c.want[:strings.Index(c.want, "/apps")]
		if env["HOMESTEAD_EVERYTHING_ORIGIN"] != origin || env["HOMESTEAD_EVERYTHING_OIDC_REDIRECT_URL"] != c.want+"/_homestead/callback" {
			t.Fatalf("%s: env = %v", c.name, env)
		}
		// The Authentik provider lists the URI the app actually uses.
		found := false
		for _, u := range a.RedirectURIs(origins) {
			found = found || u == env["HOMESTEAD_EVERYTHING_OIDC_REDIRECT_URL"]
		}
		if !found {
			t.Fatalf("%s: redirect URI %s not registered in %v", c.name, env["HOMESTEAD_EVERYTHING_OIDC_REDIRECT_URL"], a.RedirectURIs(origins))
		}
	}
}

func TestPrimaryOriginPrefersPublicThenLocal(t *testing.T) {
	if got := PrimaryOrigin([]string{"https://a.lan", "https://a.local"}); got != "https://a.local" {
		t.Fatal(got)
	}
	if got := PrimaryOrigin([]string{"https://a.lan"}); got != "https://a.lan" {
		t.Fatal(got)
	}
	if got := PrimaryOrigin([]string{"https://a.lan", "https://a.local", "https://x.example.com"}); got != "https://x.example.com" {
		t.Fatal(got)
	}
	if PrimaryOrigin(nil) != "" {
		t.Fatal("empty")
	}
}
