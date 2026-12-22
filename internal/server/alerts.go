package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"homestead/internal/alerts"
	"homestead/internal/audit"
	"homestead/internal/auth"
	"homestead/internal/monitor"
	"homestead/internal/operation"
	"homestead/internal/people"
	"homestead/internal/store"
)

// Alerts (S568, ADR-071): who gets which alerts, and the recent ones.
//
//	GET /api/v1/me/alerts           -> alerts.View for the signed-in user
//	PUT /api/v1/me/alerts           {"subject","on"} -> alerts.View
//	GET /api/v1/people/{id}/alerts  -> alerts.View for that person
//	PUT /api/v1/people/{id}/alerts  {"subject","on"} -> alerts.View

// alertSettle is how long after an operation its app's alerts stay held:
// Uptime Kuma checks once a minute, and Homestead reads it once a minute.
const alertSettle = 2 * monitor.Interval

// NewAlerts builds the alert service over the operations and the people.
func (s *Server) NewAlerts(st *store.Store) *alerts.Service {
	ops := operation.New(st)
	return &alerts.Service{
		Store: st,
		Now:   time.Now,
		Grants: func(person int64) (map[string]bool, error) {
			if s.people == nil {
				return nil, people.ErrNotFound
			}
			active, grants, err := s.people.AppGrants(person)
			if err != nil || !active {
				return nil, err
			}
			out := map[string]bool{}
			for _, g := range grants {
				out[g.App] = true
			}
			return out, nil
		},
		Changing: func(subject string) (bool, error) {
			// Without sign-in, every gated public address fails too.
			for _, app := range []string{subject, authentikPackage} {
				if busy, err := ops.Changing(app, alertSettle, time.Now()); err != nil || busy {
					return busy, err
				}
			}
			return false, nil
		},
	}
}

// MountAlerts registers the alert routes.
func (s *Server) MountAlerts(st *store.Store, svc *alerts.Service) {
	log := audit.New(st)
	// self is the person behind the request, from the verified session.
	self := func(r *http.Request) (int64, error) {
		if op, ok := operatorFromContext(r.Context()); ok && op.Session.Role == auth.RolePerson {
			return op.Session.PersonID, nil
		}
		return alerts.Owner, nil
	}
	other := func(r *http.Request) (int64, error) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			return 0, people.ErrNotFound
		}
		return id, nil
	}
	refuse := func(w http.ResponseWriter, err error) {
		switch {
		case errors.Is(err, people.ErrNotFound):
			http.Error(w, "no such person", http.StatusNotFound)
		case errors.Is(err, alerts.ErrNoSubject):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, alerts.ErrNoAccess):
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		default:
			s.log.Warn("alerts failed", "error", err)
			http.Error(w, "the alerts request failed", http.StatusInternalServerError)
		}
	}
	write := func(w http.ResponseWriter, person int64) {
		view, err := svc.View(person)
		if err != nil {
			refuse(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, view)
	}
	get := func(who func(*http.Request) (int64, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			person, err := who(r)
			if err != nil {
				refuse(w, err)
				return
			}
			write(w, person)
		}
	}
	put := func(who func(*http.Request) (int64, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Subject string `json:"subject"`
				On      *bool  `json:"on"`
			}
			if !decodeResolverRequest(w, r, &req) {
				return
			}
			if req.Subject == "" || req.On == nil {
				http.Error(w, "subject and on are required", http.StatusBadRequest)
				return
			}
			person, err := who(r)
			if err == nil {
				err = svc.Set(person, req.Subject, *req.On)
			}
			if err != nil {
				refuse(w, err)
				return
			}
			whose := "the owner"
			if person != alerts.Owner {
				whose = fmt.Sprintf("person %d", person)
			}
			word := "off"
			if *req.On {
				word = "on"
			}
			// A person's session has no owner username; the audit names the ID.
			actor := operatorActor(r)
			if op, ok := operatorFromContext(r.Context()); ok && op.Session.Role == auth.RolePerson {
				actor = fmt.Sprintf("person %d", op.Session.PersonID)
			}
			if _, err := log.Record(audit.Entry{Actor: actor, Action: "alerts.set", Outcome: audit.OutcomeOK,
				Detail: fmt.Sprintf("%s %s for %s", req.Subject, word, whose)}); err != nil {
				refuse(w, err)
				return
			}
			write(w, person)
		}
	}
	s.mux.HandleFunc("GET /api/v1/me/alerts", get(self))
	s.mux.HandleFunc("PUT /api/v1/me/alerts", put(self))
	s.mux.HandleFunc("GET /api/v1/people/{id}/alerts", get(other))
	s.mux.HandleFunc("PUT /api/v1/people/{id}/alerts", put(other))
}
