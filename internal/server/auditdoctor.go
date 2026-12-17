package server

import (
	"fmt"

	"homestead/internal/audit"
	"homestead/internal/doctor"
)

// auditChainDoctorCheck warns when the audit chain is broken, the log no
// longer matches its last backup copy, or the last copy failed (S554).
func auditChainDoctorCheck(svc *audit.Service) func() []doctor.Check {
	return func() []doctor.Check {
		const name = "audit-chain"
		res, err := svc.Verify()
		if err != nil {
			return []doctor.Check{{Name: name, Status: doctor.StatusWarn, Detail: "the audit log could not be checked: " + err.Error()}}
		}
		if !res.Intact {
			return []doctor.Check{{Name: name, Status: doctor.StatusWarn, Detail: "the audit log is not intact: " + res.Reason}}
		}
		if head, ok, err := svc.CopyHead(); err == nil && ok && head.LastError != "" {
			return []doctor.Check{{Name: name, Status: doctor.StatusWarn,
				Detail: "the last copy of the audit log to backup storage failed and will be retried: " + head.LastError}}
		}
		return []doctor.Check{{Name: name, Status: doctor.StatusOK, Detail: fmt.Sprintf("the audit log is intact (%d entries)", res.Count)}}
	}
}
