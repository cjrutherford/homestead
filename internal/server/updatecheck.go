package server

import (
	"time"

	"homestead/internal/store"
	"homestead/internal/update"
)

// updateReady is the catalog's read of the last recorded update check
// for one installed app (S529): the newest version a check found and
// when. The catalog never asks a registry itself.
type updateReady struct {
	Version   string `json:"version,omitempty"`
	CheckedAt string `json:"checked_at"`
}

// recordUpdateCheck stores one package's plan result: whether anything
// moves and the first target. An uninstalled package clears its record.
// Best effort: a store failure never fails the review.
func recordUpdateCheck(st *store.Store, name string, installed bool, plan update.UpdatePlan) {
	if st == nil {
		return
	}
	if !installed {
		_, _ = st.DB().Exec(`DELETE FROM update_checks WHERE package = ?`, name)
		return
	}
	version := ""
	if len(plan.Services) > 0 {
		version = plan.Services[0].Target
		if ref, err := update.ParseImage(version); err == nil && ref.Tag != "" {
			version = ref.Tag
		}
	}
	available := 0
	if len(plan.Services) > 0 {
		available = 1
	}
	_, _ = st.DB().Exec(`INSERT INTO update_checks (package, available, version, checked_at) VALUES (?, ?, ?, ?)
ON CONFLICT(package) DO UPDATE SET available = excluded.available, version = excluded.version, checked_at = excluded.checked_at`,
		name, available, version, time.Now().UTC().Format(time.RFC3339))
}

// updatesReady reads the packages whose last recorded check found an
// update. No row, no entry: a package never checked shows nothing.
func updatesReady(st *store.Store) map[string]*updateReady {
	out := map[string]*updateReady{}
	if st == nil {
		return out
	}
	rows, err := st.DB().Query(`SELECT package, version, checked_at FROM update_checks WHERE available = 1`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var u updateReady
		if rows.Scan(&name, &u.Version, &u.CheckedAt) == nil {
			out[name] = &u
		}
	}
	return out
}
