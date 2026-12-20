package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"homestead/internal/appsso"
	"homestead/internal/doctor"
	"homestead/internal/operation"
	"homestead/internal/people"
	"homestead/internal/scheduler"
	"homestead/internal/store"
)

// GiteaBlockJobID is the scheduler job that keeps Gitea's own sign-in in
// line with People access (S556): it retries a block that failed and covers
// a change made while Gitea was down.
const (
	GiteaBlockJobID    = "people:gitea-block"
	GiteaBlockInterval = 10 * time.Minute
)

func giteaBlockSource(st *store.Store, svc func() *people.Service, now func() time.Time) scheduler.Source {
	return scheduler.SourceFunc(func() ([]scheduler.Job, error) {
		_, on, err := (appsso.Records{DB: st.DB()}).Get(people.GiteaApp)
		return []scheduler.Job{{
			ID:       GiteaBlockJobID,
			Interval: GiteaBlockInterval,
			Enabled:  err == nil && on && svc() != nil,
			Since:    now().Add(-GiteaBlockInterval),
			Build: func() (operation.Definition, error) {
				return operation.Definition{Type: "people.gitea-block", Steps: []operation.StepDef{{
					Name: "reconcile", Run: func(ctx context.Context) error {
						p := svc()
						if p == nil {
							return nil
						}
						_, err := p.ReconcileGitea(ctx, scheduler.Actor)
						return err
					},
				}}}, nil
			},
		}}, nil
	})
}

// giteaLoginChecks compares People access with Gitea's prohibit_login flag
// (S556). Nothing is reported when Gitea sign-in is not set up.
func giteaLoginChecks(ctx context.Context, c DoctorLiveConfig) []doctor.Check {
	const name = "gitea-login-block"
	if c.People == nil || c.Store == nil {
		return nil
	}
	svc := c.People()
	if svc == nil || svc.LoginState == nil {
		return nil
	}
	if _, on, err := (appsso.Records{DB: c.Store.DB()}).Get(people.GiteaApp); err != nil || !on {
		return nil
	}
	wants, err := svc.GiteaWants()
	if err != nil {
		return []doctor.Check{unknownCheck(name, "People could not be read")}
	}
	var wrong []string
	for _, w := range wants {
		state, err := svc.LoginState(ctx, people.GiteaApp, w.Username, w.Email)
		if err != nil {
			return []doctor.Check{unknownCheck(name, "Gitea did not answer, so whether its sign-in follows People access is not known")}
		}
		switch {
		case state == appsso.GiteaNoAccount:
		case w.Blocked && state == appsso.GiteaOpen:
			wrong = append(wrong, w.Username+" (should be blocked)")
		case !w.Blocked && state == appsso.GiteaBlocked:
			wrong = append(wrong, w.Username+" (should be allowed)")
		}
	}
	if len(wrong) > 0 {
		return []doctor.Check{{Name: name, Status: doctor.StatusWarn, Live: true,
			Detail: fmt.Sprintf("Gitea's sign-in block does not match People access for %s; Homestead retries every %d minutes", strings.Join(wrong, ", "), int(GiteaBlockInterval.Minutes()))}}
	}
	return []doctor.Check{{Name: name, Status: doctor.StatusOK, Live: true, Detail: "Gitea's sign-in block matches People access"}}
}
