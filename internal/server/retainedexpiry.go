package server

import (
	"context"
	"time"

	"homestead/internal/audit"
	"homestead/internal/operation"
	"homestead/internal/scheduler"
	"homestead/internal/store"
	"homestead/internal/update"
)

// retainedExpiryJobID is the daily removal of expired old database data.
const retainedExpiryJobID = "retained-data:expire"

// retainedExpirySource removes retained old data directories whose 14 days
// are over (S563, ADR-070), once a day.
func retainedExpirySource(st *store.Store, now func() time.Time) scheduler.Source {
	// A day back, so a never-run job is due at the first tick after start.
	since := now().Add(-24 * time.Hour)
	return scheduler.SourceFunc(func() ([]scheduler.Job, error) {
		return []scheduler.Job{{
			ID: retainedExpiryJobID, Interval: 24 * time.Hour, Enabled: true, Since: since,
			Build: func() (operation.Definition, error) {
				return operation.Definition{Type: "update.retained-expire", Steps: []operation.StepDef{{
					Name: "remove-expired",
					Run: func(context.Context) error {
						_, err := update.ExpireRetained(st, now(), func(action string, ok bool, detail string) {
							outcome := audit.OutcomeOK
							if !ok {
								outcome = audit.OutcomeError
							}
							_, _ = audit.New(st).Record(audit.Entry{Actor: scheduler.Actor, Action: action, Outcome: outcome, Detail: detail})
						})
						return err
					},
				}}}, nil
			},
		}}, nil
	})
}
