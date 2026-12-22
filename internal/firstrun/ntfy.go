package firstrun

import (
	"context"
	"errors"
	"strings"

	"homestead/internal/catalog"
)

// NtfyAdminAccount is the ntfy administrator Homestead creates and sends
// alerts with.
const NtfyAdminAccount = "homestead-admin"

// ntfyAddAdmin adds the administrator. The password comes on stdin and goes
// to ntfy in the environment of that one process, never in argv.
//
// VERIFIED AGAINST ntfy 2.38.4: `ntfy user add` reads NTFY_PASSWORD, exits 1
// with "already exists" for an account that is there, and works while the
// server runs.
const ntfyAddAdmin = `IFS= read -r NTFY_PASSWORD; export NTFY_PASSWORD; exec ntfy user add --role=admin "$1"`

// ntfyFirstRun makes sure ntfy has its administrator. ntfy has no setup
// screen, so nobody can claim the role before this runs.
func ntfyFirstRun(ctx context.Context, m catalog.Manifest, secrets Secrets) (Result, error) {
	f := m.FirstRun
	if f == nil || m.Name != "ntfy" || f.Account != NtfyAdminAccount || secrets == nil {
		return "", errors.New("ntfy first-run configuration is unsupported")
	}
	password, err := Password(m, secrets)
	if err != nil {
		return "", err
	}
	container := m.Name + "-" + f.Service
	return waitFor(ctx, m.Title, func() (Result, bool, error) {
		// The server creates the account database when it starts.
		if _, err := execIn(ctx, container, "", "wget", "-q", "-O", "-", "-T", "10", "http://127.0.0.1:2586/v1/health"); err != nil {
			return "", false, errors.New("ntfy is starting")
		}
		out, err := execIn(ctx, container, password+"\n", "sh", "-c", ntfyAddAdmin, "sh", f.Account)
		if err == nil {
			return Created, true, nil
		}
		if strings.Contains(out, "already exists") {
			return Ready, true, nil
		}
		return "", true, errors.New("ntfy refused to create its administrator")
	})
}
