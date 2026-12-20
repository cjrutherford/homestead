package server

import (
	"net/http"

	"homestead/internal/catalog"
	"homestead/internal/server/recipients"
	"homestead/internal/store"
)

// MountBackupRecipients serves owner-held backup recipients and the
// recovery identity export (S271, ADR-022); the handlers live in
// internal/server/recipients (S537).
func (s *Server) MountBackupRecipients(st *store.Store, secrets catalog.SecretStore, recipientsYAML string) {
	recipients.Mount(s.mux, recipients.Deps{Log: s.log, Store: st, Secrets: secrets, YAML: recipientsYAML,
		Owner: func(w http.ResponseWriter, r *http.Request) (string, bool) {
			op, ok := requireOperator(w, r)
			return op.Session.Username, ok
		}})
}
