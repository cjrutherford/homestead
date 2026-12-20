package server

import (
	"net/http"
	"path/filepath"
	"testing"

	"homestead/internal/store"
)

// S537: the moved handler groups still register on the server mux.
func TestMovedGroupsStayRegistered(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := New("127.0.0.1:0")
	srv.MountBackupRecipients(st, nil, "")
	srv.MountPlatform(st, "")
	routes := map[string]bool{}
	for _, p := range srv.Routes() {
		routes[p] = true
	}
	for _, want := range []string{"GET /api/v1/backups/recipients", "POST /api/v1/backups/identity/rotate",
		"GET /api/v1/platform/updates", "DELETE /api/v1/platform/trust-keys/{id}"} {
		if !routes[want] {
			t.Errorf("route %q not registered", want)
		}
	}
	// Reaching a handler through the server proves the wiring, not just
	// the pattern: the route answers instead of 404.
	for _, path := range []string{"/api/v1/platform/updates", "/api/v1/platform/trust-keys"} {
		if code := serveRequest(t, srv, http.MethodGet, path, nil).Code; code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, code)
		}
	}
}
