package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"homestead/internal/audit"
	"homestead/internal/auth"
)

// MountRecovery registers administrator recovery (S021) on the Unix-socket
// mux only: the 0600 socket file restricts callers to root, so this route
// never appears on TCP. Break-glass semantics — no claim-state gate, no
// session — with the existing administrator required to exist:
//
//	POST /api/v1/admins/recover  {"username", "password"} -> 200 {"id", "username"}
//	404 unknown administrator, 422 weak input, 400 malformed.
//
// Every attempt that names an administrator is audited as
// admin.recover (S548, threat model G-2). Recovery is break-glass, so a
// failed audit write is logged and does not undo or block the reset.
func (s *Server) MountRecovery(svc *auth.Service, auditSvc *audit.Service) {
	s.socketMux.HandleFunc("POST /api/v1/admins/recover", s.handleRecover(svc, auditSvc))
}

func (s *Server) recordRecover(auditSvc *audit.Service, username, outcome, detail string) {
	if auditSvc == nil {
		return
	}
	if _, err := auditSvc.Record(audit.Entry{Actor: "root (recovery socket)", Action: "admin.recover",
		Outcome: outcome, Detail: detail}); err != nil {
		s.log.Error("audit record failed", "action", "admin.recover", "username", username, "error", err)
	}
}

func (s *Server) handleRecover(svc *auth.Service, auditSvc *audit.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil || body.Username == "" || body.Password == "" {
			http.Error(w, "invalid request body (want {\"username\", \"password\"})", http.StatusBadRequest)
			return
		}
		admin, err := svc.Recover(body.Username, body.Password)
		if err != nil {
			s.recordRecover(auditSvc, body.Username, audit.OutcomeError,
				fmt.Sprintf("password reset for administrator %q failed: %v", body.Username, err))
			switch {
			case errors.Is(err, auth.ErrAdminNotFound):
				http.Error(w, "administrator not found", http.StatusNotFound)
			case errors.Is(err, auth.ErrBadUsername), errors.Is(err, auth.ErrWeakPassword), errors.Is(err, auth.ErrPasswordTooLong):
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			default:
				http.Error(w, "failed to recover administrator", http.StatusInternalServerError)
			}
			return
		}
		s.recordRecover(auditSvc, admin.Username, audit.OutcomeOK,
			fmt.Sprintf("password reset for administrator %q through the recovery socket", admin.Username))
		writeJSON(w, map[string]any{"id": admin.ID, "username": admin.Username})
	}
}
