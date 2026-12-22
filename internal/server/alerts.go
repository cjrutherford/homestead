package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"homestead/internal/alerts"
	"homestead/internal/audit"
	"homestead/internal/auth"
	"homestead/internal/doctor"
	"homestead/internal/monitor"
	"homestead/internal/operation"
	"homestead/internal/people"
	"homestead/internal/secret"
	"homestead/internal/store"
)

// Alerts (S568, ADR-071): who gets which alerts, and the recent ones.
//
//	GET /api/v1/me/alerts           -> alerts.View for the signed-in user
//	PUT /api/v1/me/alerts           {"subject","on"} -> alerts.View
//	GET /api/v1/people/{id}/alerts  -> alerts.View for that person
//	PUT /api/v1/people/{id}/alerts  {"subject","on"} -> alerts.View
//	GET, PUT, DELETE /api/v1/mail   the owner's mail server (S571)

// alertSettle is how long after an operation its app's alerts stay held:
// Uptime Kuma checks once a minute, and Homestead reads it once a minute.
const alertSettle = 2 * monitor.Interval

// NewAlerts builds the alert service over the operations and the people.
func (s *Server) NewAlerts(st *store.Store, secrets *secret.Store) *alerts.Service {
	log := audit.New(st)
	ops := operation.New(st)
	return &alerts.Service{
		Store: st,
		Now:   time.Now,
		Push:  &alerts.Push{Secrets: secrets, Now: time.Now},
		Mail:  &alerts.Mail{Store: st, Secrets: secrets, Now: time.Now},
		Address: func(person int64) (string, error) {
			if s.people == nil {
				return "", people.ErrNotFound
			}
			return s.people.Email(person)
		},
		Audit: func(person int64, ok bool, detail string) {
			outcome := audit.OutcomeOK
			if !ok {
				outcome = audit.OutcomeError
			}
			_, _ = log.Record(audit.Entry{Actor: "system", Action: "alerts.send", Outcome: outcome, Detail: alertPerson(person) + ": " + detail})
		},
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
		case errors.Is(err, alerts.ErrNoSubject), errors.Is(err, alerts.ErrNoDevice):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, alerts.ErrNoAccess), errors.Is(err, alerts.ErrNoWay), errors.Is(err, alerts.ErrPushAddress),
			errors.Is(err, alerts.ErrPushKeys), errors.Is(err, alerts.ErrDeviceName), errors.Is(err, alerts.ErrDeviceMany),
			errors.Is(err, alerts.ErrNoMail), errors.Is(err, alerts.ErrNoAddress), errors.Is(err, alerts.ErrOwnAddress),
			errors.Is(err, alerts.ErrMailAddress), errors.Is(err, alerts.ErrMailHost), errors.Is(err, alerts.ErrMailPort),
			errors.Is(err, alerts.ErrMailSecurity), errors.Is(err, alerts.ErrMailUser), errors.Is(err, alerts.ErrMailPassword):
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
			word := "off"
			if *req.On {
				word = "on"
			}
			if _, err := log.Record(audit.Entry{Actor: alertActor(r), Action: "alerts.set", Outcome: audit.OutcomeOK,
				Detail: fmt.Sprintf("%s %s for %s", req.Subject, word, alertPerson(person))}); err != nil {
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

	// mine runs a change to the signed-in user's own devices and audits it.
	mine := func(action string, change func(r *http.Request, person int64, w http.ResponseWriter) (string, bool, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			person, err := self(r)
			if err != nil {
				refuse(w, err)
				return
			}
			detail, ok, err := change(r, person, w)
			if !ok {
				return // answered already
			}
			if err == nil {
				_, err = log.Record(audit.Entry{Actor: alertActor(r), Action: action, Outcome: audit.OutcomeOK, Detail: detail})
			}
			if err != nil {
				refuse(w, err)
				return
			}
			write(w, person)
		}
	}
	s.mux.HandleFunc("POST /api/v1/me/alerts/devices", mine("alerts.way.on", func(r *http.Request, person int64, w http.ResponseWriter) (string, bool, error) {
		var req struct {
			Name string `json:"name"`
			alerts.Subscription
		}
		if !decodeResolverRequest(w, r, &req) {
			return "", false, nil
		}
		return "browser push for " + alertPerson(person), true, svc.AddDevice(person, req.Name, req.Subscription)
	}))
	s.mux.HandleFunc("DELETE /api/v1/me/alerts/devices/{id}", mine("alerts.way.off", func(r *http.Request, person int64, _ http.ResponseWriter) (string, bool, error) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			return "", true, alerts.ErrNoDevice
		}
		return fmt.Sprintf("browser or email %d for %s", id, alertPerson(person)), true, svc.RemoveDevice(person, id)
	}))
	s.mux.HandleFunc("POST /api/v1/me/alerts/email", mine("alerts.way.on", func(r *http.Request, person int64, w http.ResponseWriter) (string, bool, error) {
		var req struct {
			Address string `json:"address"`
		}
		if !decodeResolverRequest(w, r, &req) {
			return "", false, nil
		}
		return "email for " + alertPerson(person), true, svc.AddEmail(person, req.Address)
	}))
	s.mountMail(svc.Mail, log, refuse)
	s.mux.HandleFunc("POST /api/v1/me/alerts/test", func(w http.ResponseWriter, r *http.Request) {
		person, err := self(r)
		if err != nil {
			refuse(w, err)
			return
		}
		results, err := svc.Test(r.Context(), person)
		if err != nil {
			refuse(w, err)
			return
		}
		writeJSON(w, map[string]any{"results": results})
	})
}

// mountMail registers the owner's mail server. The password goes in and never
// comes out again.
func (s *Server) mountMail(m *alerts.Mail, log *audit.Service, refuse func(http.ResponseWriter, error)) {
	type mailView struct {
		Configured bool `json:"configured"`
		alerts.MailServer
	}
	write := func(w http.ResponseWriter) {
		server, ok, err := m.Server()
		if err != nil {
			refuse(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, mailView{ok, server})
	}
	done := func(w http.ResponseWriter, r *http.Request, action string, err error) {
		var failed *alerts.MailError
		if errors.As(err, &failed) {
			http.Error(w, failed.Detail(), http.StatusUnprocessableEntity)
			return
		}
		if err == nil {
			_, err = log.Record(audit.Entry{Actor: operatorActor(r), Action: action, Outcome: audit.OutcomeOK})
		}
		if err != nil {
			refuse(w, err)
			return
		}
		write(w)
	}
	s.mux.HandleFunc("GET /api/v1/mail", func(w http.ResponseWriter, _ *http.Request) { write(w) })
	s.mux.HandleFunc("PUT /api/v1/mail", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			alerts.MailServer
			Password string `json:"password"`
		}
		if !decodeResolverRequest(w, r, &req) {
			return
		}
		done(w, r, "mail.set", m.Set(r.Context(), req.MailServer, req.Password))
	})
	s.mux.HandleFunc("DELETE /api/v1/mail", func(w http.ResponseWriter, r *http.Request) {
		done(w, r, "mail.remove", m.Remove())
	})
}

func alertPerson(person int64) string {
	if person == alerts.Owner {
		return "the owner"
	}
	return fmt.Sprintf("person %d", person)
}

// alertActor names the audit actor. A person's session has no username.
func alertActor(r *http.Request) string {
	if op, ok := operatorFromContext(r.Context()); ok && op.Session.Role == auth.RolePerson {
		return alertPerson(op.Session.PersonID)
	}
	return operatorActor(r)
}

// alertDeliveryDoctorCheck warns while a browser or a mail server has not
// taken messages for an hour or more (ADR-071 section 5).
func alertDeliveryDoctorCheck(st *store.Store, svc *alerts.Service) func() []doctor.Check {
	return func() []doctor.Check {
		failing, err := svc.Failing()
		if err != nil || len(failing) == 0 {
			return nil
		}
		var who []string
		for _, id := range failing {
			name := alertPerson(id)
			if id != alerts.Owner {
				_ = st.DB().QueryRow(`SELECT display_name FROM people WHERE id = ?`, id).Scan(&name)
			}
			who = append(who, name)
		}
		return []doctor.Check{{Name: "alert-delivery", Status: doctor.StatusWarn,
			Detail: "Alerts did not arrive for an hour for: " + strings.Join(who, ", ") + ". Alerts on the apps page shows which browser or email address failed, and can send a test. For email, also check the mail server on the Monitoring page."}}
	}
}
