// Package alerts turns monitor states into alerts and keeps who wants which
// (S568, ADR-071). An alert is about a subject: an app, or for the owner also
// the dashboard, sign-in and any monitor the owner made.
package alerts

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"homestead/internal/store"
)

// Owner is the person ID the owner's own choices are stored under.
const Owner int64 = 0

// The states an alert can report.
const (
	Up = "up"
	// Unreachable: the app runs, but its public address does not answer.
	Unreachable = "unreachable"
	Down        = "down"
	// Attention and Fine are the words for server health, which is not up
	// or down (S570). Only the owner gets those.
	Attention = "attention"
	Fine      = "fine"
)

const (
	keepEvents = 30 * 24 * time.Hour
	recentAge  = 7 * 24 * time.Hour
	recentMax  = 20
)

// The refusals Set can return.
var (
	ErrNoSubject = errors.New("nothing with that name is monitored")
	ErrNoAccess  = errors.New("this person cannot open that app")
)

// Service raises alerts and keeps the choices.
type Service struct {
	Store *store.Store
	// Grants are the apps a person can open now; empty while disabled.
	Grants func(person int64) (map[string]bool, error)
	// Changing reports whether Homestead is changing the subject, which
	// holds its alerts.
	Changing func(subject string) (bool, error)
	// Push sends to browsers.
	Push *Push
	// Mail sends email.
	Mail *Mail
	// Ntfy sends to the ntfy app.
	Ntfy *Ntfy
	// Address is the email address the owner keeps for a person.
	Address func(person int64) (string, error)
	// Audit records one delivery; the detail has no text and no address.
	Audit func(person int64, ok bool, detail string)
	Now   func() time.Time
}

// Event is one alert. It never has an address, an error text or a container
// name, so it can be shown to anyone who may open the app.
type Event struct {
	Subject string    `json:"subject,omitempty"`
	Title   string    `json:"title"`
	State   string    `json:"state"`
	At      time.Time `json:"at"`
}

// Choice is one subject and whether this person gets its alerts.
type Choice struct {
	Subject string `json:"subject"`
	Title   string `json:"title"`
	On      bool   `json:"on"`
}

// View is what one person can choose, and their alerts of the last week.
type View struct {
	// Monitoring is false while nothing is checked, so nothing can alert.
	Monitoring bool     `json:"monitoring"`
	Choices    []Choice `json:"choices"`
	Recent     []Event  `json:"recent"`
	// Devices are the browsers, the email address and the ntfy account
	// that get this person's alerts.
	Devices []Device `json:"devices"`
	// PushKey is what a browser needs to turn alerts on.
	PushKey string `json:"push_key"`
	// Email is whether email can be turned on.
	Email EmailWay `json:"email"`
	// Ntfy is whether the ntfy app can be used.
	Ntfy NtfyWay `json:"ntfy"`
}

type reading struct{ title, app, public string }

// condition is what the monitors say, or "" when they do not settle it.
func (r reading) condition() string {
	settled := func(s string) bool { return s == "up" || s == "down" }
	switch {
	case r.app == "down":
		return Down
	case r.app == "checking" || r.public == "checking":
		return ""
	case r.public == "down":
		return Unreachable
	case settled(r.app) || settled(r.public):
		return Up
	}
	return "" // paused, in maintenance or unknown
}

// word is the state as the alert says it.
func word(subject, cond string) string {
	if strings.HasPrefix(subject, "health:") {
		if cond == Up {
			return Fine
		}
		return Attention
	}
	return cond
}

// readings groups the stored monitor states by subject.
func (s *Service) readings() (map[string]reading, error) {
	rows, err := s.Store.DB().Query(`SELECT ref, name, status FROM monitor_states`)
	if err != nil {
		return nil, fmt.Errorf("alerts: read monitors: %w", err)
	}
	defer rows.Close()
	out := map[string]reading{}
	for rows.Next() {
		var ref, name, status string
		if err := rows.Scan(&ref, &name, &status); err != nil {
			return nil, fmt.Errorf("alerts: read monitors: %w", err)
		}
		if ref == "group" {
			continue // it only repeats its members
		}
		if app, ok := strings.CutPrefix(ref, "public:"); ok {
			r := out[app]
			r.public = status
			if r.title == "" {
				r.title = strings.TrimSuffix(name, " (public address)")
			}
			out[app] = r
			continue
		}
		subject := strings.TrimPrefix(ref, "app:")
		r := out[subject]
		r.title, r.app = name, status
		out[subject] = r
	}
	return out, rows.Err()
}

type state struct{ title, told, seen, seenAt string }

func (s *Service) states() (map[string]state, error) {
	rows, err := s.Store.DB().Query(`SELECT subject, title, told, seen, seen_at FROM alert_states`)
	if err != nil {
		return nil, fmt.Errorf("alerts: read: %w", err)
	}
	defer rows.Close()
	out := map[string]state{}
	for rows.Next() {
		var subject string
		var st state
		if err := rows.Scan(&subject, &st.title, &st.told, &st.seen, &st.seenAt); err != nil {
			return nil, fmt.Errorf("alerts: read: %w", err)
		}
		out[subject] = st
	}
	return out, rows.Err()
}

// Run compares the monitors with what was last told and records an alert for
// each change. A change must be seen in two runs in a row: the app and its
// public address fail up to a minute apart, and that is one outage.
func (s *Service) Run() error {
	now, err := s.readings()
	if err != nil {
		return err
	}
	before, err := s.states()
	if err != nil {
		return err
	}
	stamp := s.Now().UTC().Format(time.RFC3339)
	next := map[string]state{}
	var events []Event
	for subject, r := range now {
		st, known := before[subject]
		if !known {
			st.told = Up // so something that is down from the start alerts
		}
		st.title = r.title
		cond := r.condition()
		switch {
		case cond == "", cond == st.told:
			// Paused, in maintenance or checking also ends the row: what was seen
			// before it does not confirm what is seen after it.
			st.seen, st.seenAt = "", ""
		case cond != st.seen:
			st.seen, st.seenAt = cond, stamp
		default:
			held, err := s.Changing(subject)
			if err != nil {
				return err
			}
			if !held {
				at, _ := time.Parse(time.RFC3339, st.seenAt)
				events = append(events, Event{Subject: subject, Title: st.title, State: word(subject, cond), At: at})
				st.told, st.seen, st.seenAt = cond, "", ""
			}
		}
		next[subject] = st
	}
	return s.save(before, next, events)
}

func (s *Service) save(before, next map[string]state, events []Event) error {
	tx, err := s.Store.DB().Begin()
	if err != nil {
		return fmt.Errorf("alerts: save: %w", err)
	}
	defer tx.Rollback() // no-op after Commit
	run := func(query string, args ...any) {
		if err == nil {
			_, err = tx.Exec(query, args...)
		}
	}
	for subject := range before {
		if _, ok := next[subject]; !ok {
			run(`DELETE FROM alert_states WHERE subject = ?`, subject)
		}
	}
	for subject, st := range next {
		if before[subject] != st {
			run(`INSERT INTO alert_states (subject, title, told, seen, seen_at) VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(subject) DO UPDATE SET title = excluded.title, told = excluded.told, seen = excluded.seen, seen_at = excluded.seen_at`,
				subject, st.title, st.told, st.seen, st.seenAt)
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].Title < events[j].Title })
	ids := []int64{}
	for _, e := range events {
		if err == nil {
			var id int64
			err = tx.QueryRow(`INSERT INTO alert_events (subject, title, state, at) VALUES (?, ?, ?, ?) RETURNING id`,
				e.Subject, e.Title, e.State, e.At.Format(time.RFC3339)).Scan(&id)
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 {
		// One message per device for the whole run. Who may get which alert
		// is decided when it is sent.
		list, _ := json.Marshal(ids) // integers always encode
		stamp := s.stamp(s.Now())
		run(`INSERT INTO alert_outbox (device_id, events, created_at, next_at) SELECT id, ?, ?, ? FROM alert_devices`, string(list), stamp, stamp)
	}
	run(`DELETE FROM alert_events WHERE at < ?`, s.Now().Add(-keepEvents).UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("alerts: save: %w", err)
	}
	return tx.Commit()
}

// choices are the subjects the person may choose now, by subject. This is
// also the access check: a stored choice for an app the person can no longer
// open is not in it.
func (s *Service) choices(person int64) (map[string]Choice, error) {
	states, err := s.states()
	if err != nil {
		return nil, err
	}
	var grants map[string]bool
	if person != Owner {
		if grants, err = s.Grants(person); err != nil {
			return nil, err
		}
	}
	out := map[string]Choice{}
	for subject, st := range states {
		if person == Owner || grants[subject] {
			out[subject] = Choice{Subject: subject, Title: st.title, On: person == Owner}
		}
	}
	rows, err := s.Store.DB().Query(`SELECT subject, enabled FROM alert_choices WHERE person_id = ?`, person)
	if err != nil {
		return nil, fmt.Errorf("alerts: read choices: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var subject string
		var on bool
		if err := rows.Scan(&subject, &on); err != nil {
			return nil, fmt.Errorf("alerts: read choices: %w", err)
		}
		if c, ok := out[subject]; ok {
			c.On = on
			out[subject] = c
		}
	}
	return out, rows.Err()
}

// View returns the person's choices and recent alerts.
func (s *Service) View(person int64) (View, error) {
	v := View{Choices: []Choice{}, Recent: []Event{}, Devices: []Device{}}
	choices, err := s.choices(person)
	if err != nil {
		return v, err
	}
	err = s.Store.DB().QueryRow(`SELECT enabled FROM monitoring WHERE id = 1`).Scan(&v.Monitoring)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return v, fmt.Errorf("alerts: read: %w", err)
	}
	for _, c := range choices {
		v.Choices = append(v.Choices, c)
	}
	sort.Slice(v.Choices, func(i, j int) bool {
		a, b := v.Choices[i], v.Choices[j]
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.Subject < b.Subject
	})
	rows, err := s.Store.DB().Query(`SELECT subject, title, state, at FROM alert_events WHERE at >= ? ORDER BY id DESC`,
		s.Now().Add(-recentAge).UTC().Format(time.RFC3339))
	if err != nil {
		return v, fmt.Errorf("alerts: read: %w", err)
	}
	defer rows.Close()
	for rows.Next() && len(v.Recent) < recentMax {
		var e Event
		var at string
		if err := rows.Scan(&e.Subject, &e.Title, &e.State, &at); err != nil {
			return v, fmt.Errorf("alerts: read: %w", err)
		}
		if !choices[e.Subject].On {
			continue
		}
		e.At, _ = time.Parse(time.RFC3339, at)
		v.Recent = append(v.Recent, e)
	}
	if err := rows.Err(); err != nil {
		return v, err
	}
	rows.Close() // the store has one connection
	if v.Devices, err = s.Devices(person); err != nil {
		return v, err
	}
	if v.Email, err = s.emailWay(person); err != nil {
		return v, err
	}
	if v.Ntfy, err = s.Ntfy.Way(); err != nil {
		return v, err
	}
	v.PushKey, err = s.Push.PublicKey()
	return v, err
}

// Set turns one subject's alerts on or off for a person. The person and the
// owner change the same choice, so the last change wins.
func (s *Service) Set(person int64, subject string, on bool) error {
	choices, err := s.choices(person)
	if err != nil {
		return err
	}
	if _, ok := choices[subject]; !ok {
		states, err := s.states()
		if err != nil {
			return err
		}
		if _, ok := states[subject]; ok && person != Owner {
			return ErrNoAccess
		}
		return ErrNoSubject
	}
	if _, err := s.Store.DB().Exec(`INSERT INTO alert_choices (person_id, subject, enabled) VALUES (?, ?, ?)
		ON CONFLICT(person_id, subject) DO UPDATE SET enabled = excluded.enabled`, person, subject, on); err != nil {
		return fmt.Errorf("alerts: save: %w", err)
	}
	return nil
}
