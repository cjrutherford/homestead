package update

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// registryDouble is a local registry v2 with a token endpoint. Nothing
// here touches the network.
func registryDouble(t *testing.T, digest string) (*httptest.Server, *[]string) {
	t.Helper()
	var seen []string
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, "token "+r.URL.Query().Get("scope"))
		_, _ = w.Write([]byte(`{"token":"t0k"}`))
	})
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer t0k" {
			w.Header().Set("Www-Authenticate", `Bearer realm="`+srv.URL+`/token",service="reg",scope="repository:owner/app:pull"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !strings.Contains(r.Header.Get("Accept"), "application/vnd.oci.image.index.v1+json") ||
			!strings.Contains(r.Header.Get("Accept"), "application/vnd.docker.distribution.manifest.list.v2+json") {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		if strings.HasSuffix(r.URL.Path, "/missing") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Docker-Content-Digest", digest)
		w.WriteHeader(http.StatusOK)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &seen
}

func TestRegistryResolverFollowsTokenChallenge(t *testing.T) {
	want := fakeDigest("x")
	srv, seen := registryDouble(t, want)
	r := RegistryResolver{Endpoint: func(host string) string {
		if host != "ghcr.io" {
			t.Errorf("host = %q", host)
		}
		return srv.URL
	}}
	got, err := r.ResolveDigest("ghcr.io/owner/app:v1.2@" + fakeDigest("stale"))
	if err != nil || got != want {
		t.Fatalf("got %q, %v", got, err)
	}
	joined := strings.Join(*seen, "|")
	if !strings.Contains(joined, "token repository:owner/app:pull") || !strings.Contains(joined, "HEAD /v2/owner/app/manifests/v1.2") {
		t.Fatalf("calls = %v", *seen)
	}
}

func TestRegistryResolverDockerHubDefaults(t *testing.T) {
	srv, seen := registryDouble(t, fakeDigest("hub"))
	r := RegistryResolver{Endpoint: func(host string) string {
		if host != "registry-1.docker.io" {
			t.Errorf("host = %q", host)
		}
		return srv.URL
	}}
	if _, err := r.ResolveDigest("redis:7"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(*seen, "|"), "HEAD /v2/library/redis/manifests/7") {
		t.Fatalf("calls = %v", *seen)
	}
}

func TestRegistryResolverFailuresAreErrors(t *testing.T) {
	srv, _ := registryDouble(t, "not-a-digest")
	r := RegistryResolver{Endpoint: func(string) string { return srv.URL }}
	if _, err := r.ResolveDigest("ghcr.io/owner/app:v1"); err == nil || !strings.Contains(err.Error(), "no usable digest") {
		t.Fatalf("bad digest err = %v", err)
	}
	if _, err := r.ResolveDigest("ghcr.io/owner/app:missing"); err == nil || !strings.Contains(err.Error(), "no such tag") {
		t.Fatalf("missing tag err = %v", err)
	}
	if _, err := r.ResolveDigest("ghcr.io/owner/app"); err == nil {
		t.Fatal("an untagged reference has nothing to resolve")
	}
	down := RegistryResolver{Endpoint: func(string) string { return "http://127.0.0.1:1" }}
	if _, err := down.ResolveDigest("ghcr.io/owner/app:v1"); err == nil {
		t.Fatal("unreachable registry must fail")
	}
}
