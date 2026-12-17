package server

import (
	"net/http"
	"time"

	"homestead/internal/doctor"
	"homestead/internal/server/platform"
	"homestead/internal/store"
)

// Production locations for platform apply (S265, ADR-027); defined with
// the platform routes in internal/server/platform (S537).
const (
	PlatformBinDir    = platform.PlatformBinDir
	PlatformUnit      = platform.PlatformUnit
	PlatformApplyUnit = platform.PlatformApplyUnit
	ApplyStaleAfter   = platform.ApplyStaleAfter
)

// MountPlatform serves platform release verification (S264, ADR-025);
// the handlers live in internal/server/platform.
func (s *Server) MountPlatform(st *store.Store, trustYAML string) {
	platform.Mount(s.mux, platform.Deps{Log: s.log, Store: st, TrustYAML: trustYAML, Addr: s.addr, SocketPath: s.SocketPath,
		Owner: func(w http.ResponseWriter, r *http.Request) (string, bool) {
			op, ok := requireOperator(w, r)
			return op.Session.Username, ok
		}})
}

func keyStatus(err error) int { return platform.KeyStatus(err) }

func platformDoctorCheck(st *store.Store) func() []doctor.Check { return platform.DoctorCheck(st) }

func platformApplyDoctorCheck(st *store.Store, now func() time.Time) func() []doctor.Check {
	return platform.ApplyDoctorCheck(st, now)
}

// keyBody is the craft key routes' request body (the platform routes
// carry their own copy).
type keyBody struct {
	PublicKey string `json:"public_key"`
	Label     string `json:"label"`
}
