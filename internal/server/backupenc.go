package server

import (
	"homestead/internal/catalog"
	"homestead/internal/doctor"
	"homestead/internal/server/recipients"
	"homestead/internal/store"
)

// The backup encryption doctor checks live with the recipient routes in
// internal/server/recipients (S537).
func backupEncryptionDoctorCheck(st *store.Store) func() []doctor.Check {
	return recipients.EncryptionDoctorCheck(st)
}

func backupRewrapDoctorCheck(st *store.Store, secrets catalog.SecretStore) func() []doctor.Check {
	return recipients.RewrapDoctorCheck(st, secrets)
}
