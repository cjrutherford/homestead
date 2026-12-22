package server

import (
	"context"
	"fmt"
	"time"

	"homestead/internal/audit"
	"homestead/internal/backup"
	"homestead/internal/catalog"
	"homestead/internal/discover"
	"homestead/internal/operation"
	"homestead/internal/scheduler"
	"homestead/internal/storage"
	"homestead/internal/store"
)

// auditCopyDelay places the audit copy after the night's app backups,
// which all start at the policy time.
const auditCopyDelay = 15 * time.Minute

const auditCopyJobID = "backup-audit:copy"

// auditCopyJob is the nightly audit copy (S554, ADR-067): the entries added
// since the last copy go to the backup storage the app backups use. A
// failed copy never fails the night's app backups, which run as their own
// jobs. It is recorded as an audit entry with outcome error plus a warning
// in Doctor, and the next night copies the same entries again.
func auditCopyJob(st *store.Store, secrets catalog.SecretStore, now func() time.Time, policy backup.Policy, at *scheduler.Daily) scheduler.Job {
	later := time.Date(2000, 1, 1, at.Hour, at.Minute, 0, 0, time.UTC).Add(auditCopyDelay)
	atCopy := &scheduler.Daily{Hour: later.Hour(), Minute: later.Minute(), Location: at.Location}
	return scheduler.Job{
		ID: auditCopyJobID, Interval: 24 * time.Hour, At: atCopy,
		Enabled: policy.Enabled, Since: policy.UpdatedAt,
		Build: func() (operation.Definition, error) {
			discovered, err := discover.DiscoverStorage()
			if err != nil {
				return operation.Definition{}, err
			}
			dest, err := backup.ResolveDestination(storage.NewAssignments(st), discovered)
			if err != nil {
				return operation.Definition{}, classifyDestinationError(err)
			}
			keys, err := backupKeyStore(secrets)
			if err != nil {
				return operation.Definition{}, err
			}
			svc := audit.New(st)
			return operation.Definition{Type: "backup.audit", Steps: []operation.StepDef{{
				Name: "copy-audit",
				Run: func(ctx context.Context) error {
					return runAuditCopy(st, svc, dest, keys, now)
				},
			}}}, nil
		},
	}
}

// runAuditCopy copies and reports. It returns nil on a copy failure after
// recording it, so the failure is a warning and not a failed run.
func runAuditCopy(st *store.Store, svc *audit.Service, dest string, keys backup.KeyStore, now func() time.Time) error {
	recipients, release, err := backup.AcquireRecipients(keys, backup.NewRecipientStore(st))
	if err == nil {
		defer release()
		var copied *backup.AuditCopy
		copied, err = backup.CopyAudit(svc, dest, recipients, now())
		if err == nil {
			detail := "no new entries"
			if copied != nil {
				detail = fmt.Sprintf("copied entries %d-%d to audit/", copied.FirstID, copied.LastID)
			}
			_, _ = svc.Record(audit.Entry{Actor: scheduler.Actor, Action: "backup.audit.copy", Outcome: audit.OutcomeOK, Detail: detail})
			return nil
		}
	}
	_ = svc.SetCopyError(err.Error())
	_, _ = svc.Record(audit.Entry{Actor: scheduler.Actor, Action: "backup.audit.copy", Outcome: audit.OutcomeError,
		Detail: "the audit copy failed and will be retried next night: " + err.Error()})
	return nil
}
