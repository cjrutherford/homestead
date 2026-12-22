package alerts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// deliverEvery is how often waiting messages are looked at.
	deliverEvery = 15 * time.Second
	// retryFor is how long a failed message is sent again.
	retryFor = time.Hour
	// maxDevices bounds one person's browsers.
	maxDevices = 10
	// maxAlerts bounds the alerts one push message names; it must stay small.
	maxAlerts = 8
	maxTitle  = 60
)

// The refusals of the device routes.
var (
	ErrNoDevice   = errors.New("no such browser, email address or ntfy app")
	ErrDeviceName = errors.New("the name must have 1 to 60 characters")
	ErrDeviceMany = fmt.Errorf("at most %d browsers can get alerts; remove one first", maxDevices)
	ErrNoWay      = errors.New("nothing gets your alerts yet; turn them on in a browser, by email or through ntfy first")
)

// The kinds of Device.
const (
	KindPush  = "push"
	KindEmail = "email"
	KindNtfy  = "ntfy"
)

// Device is one browser, the email address or the ntfy account that gets a
// person's alerts.
// Mark lets a browser find itself in the list; its push address never leaves
// the server.
type Device struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Mark      string    `json:"mark"`
	CreatedAt time.Time `json:"created_at"`
	// FailedAt is set when messages could not be delivered for an hour, and
	// cleared by the next one that is.
	FailedAt *time.Time `json:"failed_at"`
}

// TestResult is what happened to a test message on one device.
type TestResult struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// message is what the browser gets. It holds only titles, states and times.
type message struct {
	Test   bool    `json:"test,omitempty"`
	Alerts []Event `json:"alerts,omitempty"`
	// More counts alerts left out of a long message.
	More int `json:"more,omitempty"`
}

type device struct {
	Device
	person int64
	sub    Subscription
	// address is the email address, or the ntfy topic.
	address string
}

func (s *Service) devices(where string, args ...any) ([]device, error) {
	rows, err := s.Store.DB().Query(`SELECT id, person_id, kind, address, name, endpoint, p256dh, auth, created_at, failed_at FROM alert_devices `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("alerts: read devices: %w", err)
	}
	defer rows.Close()
	var out []device
	for rows.Next() {
		var d device
		var created, failed string
		if err := rows.Scan(&d.ID, &d.person, &d.Kind, &d.address, &d.Name, &d.sub.Endpoint, &d.sub.P256DH, &d.sub.Auth, &created, &failed); err != nil {
			return nil, fmt.Errorf("alerts: read devices: %w", err)
		}
		if d.Kind == KindPush {
			sum := sha256.Sum256([]byte(d.sub.Endpoint))
			d.Mark = hex.EncodeToString(sum[:])
		}
		d.CreatedAt, _ = time.Parse(time.RFC3339, created)
		if at, err := time.Parse(time.RFC3339, failed); err == nil {
			d.FailedAt = &at
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close() // the store has one connection
	for i, d := range out {
		if d.Kind != KindEmail {
			continue
		}
		if d.person != Owner {
			if out[i].address, err = s.Address(d.person); err != nil {
				return nil, err
			}
		}
		out[i].Name = "Email to " + out[i].address
		if out[i].address == "" {
			out[i].Name = "Email (no address)"
		}
	}
	return out, nil
}

// Devices lists everything that gets the person's alerts.
func (s *Service) Devices(person int64) ([]Device, error) {
	found, err := s.devices(`WHERE person_id = ? ORDER BY id`, person)
	if err != nil {
		return nil, err
	}
	out := []Device{}
	for _, d := range found {
		out = append(out, d.Device)
	}
	return out, nil
}

// AddDevice turns alerts on in a browser. The same browser again replaces its
// entry, also when another person now uses it: they hold its keys.
func (s *Service) AddDevice(person int64, name string, sub Subscription) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 || strings.ContainsFunc(name, unicode.IsControl) {
		return ErrDeviceName
	}
	if err := sub.check(); err != nil {
		return err
	}
	var others int
	if err := s.Store.DB().QueryRow(`SELECT COUNT(*) FROM alert_devices WHERE kind = 'push' AND person_id = ? AND endpoint != ?`, person, sub.Endpoint).Scan(&others); err != nil {
		return fmt.Errorf("alerts: read devices: %w", err)
	}
	if others >= maxDevices {
		return ErrDeviceMany
	}
	// Replacing the row also drops messages that waited for the person before.
	tx, err := s.Store.DB().Begin()
	if err != nil {
		return fmt.Errorf("alerts: save device: %w", err)
	}
	defer tx.Rollback() // no-op after Commit
	if _, err := tx.Exec(`DELETE FROM alert_outbox WHERE device_id IN (SELECT id FROM alert_devices WHERE endpoint = ?)`, sub.Endpoint); err != nil {
		return fmt.Errorf("alerts: save device: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM alert_devices WHERE endpoint = ?`, sub.Endpoint); err != nil {
		return fmt.Errorf("alerts: save device: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO alert_devices (person_id, name, endpoint, p256dh, auth, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		person, name, sub.Endpoint, sub.P256DH, sub.Auth, s.stamp(s.Now())); err != nil {
		return fmt.Errorf("alerts: save device: %w", err)
	}
	return tx.Commit()
}

// RemoveDevice turns alerts off in one of the person's browsers, by email or
// through ntfy.
func (s *Service) RemoveDevice(person, id int64) error {
	var kind string
	_ = s.Store.DB().QueryRow(`SELECT kind FROM alert_devices WHERE id = ? AND person_id = ?`, id, person).Scan(&kind)
	res, err := s.Store.DB().Exec(`DELETE FROM alert_devices WHERE id = ? AND person_id = ?`, id, person)
	if err != nil {
		return fmt.Errorf("alerts: remove device: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return ErrNoDevice
	}
	if _, err = s.Store.DB().Exec(`DELETE FROM alert_outbox WHERE device_id = ?`, id); err != nil {
		return err
	}
	if kind == KindNtfy {
		_ = s.Ntfy.Sweep(context.Background()) // the hourly sweep repeats it
	}
	return nil
}

// Test sends a message to every way the person turned on, now and once.
func (s *Service) Test(ctx context.Context, person int64) ([]TestResult, error) {
	found, err := s.devices(`WHERE person_id = ? ORDER BY id`, person)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, ErrNoWay
	}
	out := []TestResult{}
	for _, d := range found {
		r := TestResult{Name: d.Name}
		if err := s.send(ctx, d, message{Test: true}); err != nil {
			r.Error = err.Error()
		}
		out = append(out, r)
	}
	return out, nil
}

// send sends to one device and keeps the device's state right.
func (s *Service) send(ctx context.Context, d device, m message) error {
	var err error
	switch d.Kind {
	case KindEmail:
		if d.address == "" {
			err = ErrNoAddress
		} else {
			err = s.Mail.Send(ctx, d.address, m)
		}
	case KindNtfy:
		err = s.Ntfy.Send(ctx, d.person, d.address, m, s.Now())
	default:
		var text []byte
		if text, err = json.Marshal(m); err != nil {
			return err
		}
		err = s.Push.Send(ctx, d.sub, text)
	}
	switch {
	case errors.Is(err, errPushGone):
		if rerr := s.RemoveDevice(d.person, d.ID); rerr != nil && !errors.Is(rerr, ErrNoDevice) {
			return rerr
		}
	case (err == nil || errors.Is(err, errNtfySignal)) && d.FailedAt != nil:
		if _, uerr := s.Store.DB().Exec(`UPDATE alert_devices SET failed_at = '' WHERE id = ?`, d.ID); uerr != nil {
			return uerr
		}
	}
	return err
}

// Loop delivers waiting messages until ctx ends, and removes ntfy accounts
// nobody uses.
func (s *Service) Loop(ctx context.Context, onError func(error)) {
	tick := time.NewTicker(deliverEvery)
	defer tick.Stop()
	var swept time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.Deliver(ctx); err != nil && ctx.Err() == nil {
				onError(err)
			}
			if time.Since(swept) >= ntfySweepEvery {
				swept = time.Now()
				if err := s.Ntfy.Sweep(ctx); err != nil && ctx.Err() == nil {
					onError(err)
				}
			}
		}
	}
}

type waiting struct {
	id, device int64
	events     []int64
	created    time.Time
	tries      int
}

// due lists what to send now. Browsers come first and email last, so a server
// that does not answer does not hold up the others.
func (s *Service) due() ([]waiting, error) {
	rows, err := s.Store.DB().Query(`SELECT id, device_id, events, created_at, tries FROM alert_outbox WHERE next_at <= ?
		ORDER BY (SELECT CASE kind WHEN 'email' THEN 2 WHEN 'ntfy' THEN 1 ELSE 0 END FROM alert_devices WHERE id = device_id), id`, s.stamp(s.Now()))
	if err != nil {
		return nil, fmt.Errorf("alerts: read outbox: %w", err)
	}
	defer rows.Close()
	var out []waiting
	for rows.Next() {
		var w waiting
		var events, created string
		if err := rows.Scan(&w.id, &w.device, &events, &created, &w.tries); err != nil {
			return nil, fmt.Errorf("alerts: read outbox: %w", err)
		}
		if err := json.Unmarshal([]byte(events), &w.events); err != nil {
			return nil, fmt.Errorf("alerts: read outbox: %w", err)
		}
		w.created, _ = time.Parse(time.RFC3339, created)
		out = append(out, w)
	}
	return out, rows.Err()
}

// Deliver sends every message that is due. One that fails stays and is sent
// again later; after an hour its device is marked and Doctor shows it.
func (s *Service) Deliver(ctx context.Context) error {
	due, err := s.due()
	if err != nil {
		return err
	}
	var problems []error
	for _, w := range due {
		if ctx.Err() != nil {
			break // it stays in the outbox for the next start
		}
		if err := s.deliver(ctx, w); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

func (s *Service) deliver(ctx context.Context, w waiting) error {
	drop := func() error {
		_, err := s.Store.DB().Exec(`DELETE FROM alert_outbox WHERE id = ?`, w.id)
		return err
	}
	found, err := s.devices(`WHERE id = ?`, w.device)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return drop()
	}
	d := found[0]
	// Access and choices are read again now, not when the alert was raised.
	choices, err := s.choices(d.person)
	if err != nil {
		return err
	}
	var m message
	for _, id := range w.events {
		e, err := s.event(id)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !choices[e.Subject].On) {
			continue
		}
		if err != nil {
			return err
		}
		if len(m.Alerts) == maxAlerts {
			m.More++
			continue
		}
		e.Title = clip(e.Title, maxTitle)
		e.Subject = "" // the browser does not need it
		m.Alerts = append(m.Alerts, e)
	}
	if len(m.Alerts) == 0 {
		return drop()
	}
	how := map[string]string{KindPush: "browser push", KindEmail: "email", KindNtfy: "ntfy"}[d.Kind]
	now := s.Now()
	switch err := s.send(ctx, d, m); {
	case ctx.Err() != nil:
		return nil // stopping: not a failure of the device
	case err == nil:
		s.record(d.person, true, how)
		return drop()
	case errors.Is(err, errNtfySignal):
		s.record(d.person, false, how+": "+err.Error())
		return drop()
	case errors.Is(err, errPushGone):
		s.record(d.person, false, "browser push: the browser ended it, so it was removed")
		return nil // removed with the device
	case now.Sub(w.created) < retryFor:
		wait := min(time.Minute<<min(w.tries, 4), 10*time.Minute)
		_, err := s.Store.DB().Exec(`UPDATE alert_outbox SET next_at = ?, tries = tries + 1 WHERE id = ?`, s.stamp(now.Add(wait)), w.id)
		return err
	default:
		if _, uerr := s.Store.DB().Exec(`UPDATE alert_devices SET failed_at = ? WHERE id = ?`, s.stamp(now), d.ID); uerr != nil {
			return uerr
		}
		s.record(d.person, false, how+": "+err.Error())
		return drop()
	}
}

func (s *Service) event(id int64) (Event, error) {
	var e Event
	var at string
	err := s.Store.DB().QueryRow(`SELECT subject, title, state, at FROM alert_events WHERE id = ?`, id).Scan(&e.Subject, &e.Title, &e.State, &at)
	e.At, _ = time.Parse(time.RFC3339, at)
	return e, err
}

// record audits a delivery: who and how, never the text or the address.
func (s *Service) record(person int64, ok bool, detail string) {
	if s.Audit != nil {
		s.Audit(person, ok, detail)
	}
}

// Failing lists the people with a device that messages do not reach.
func (s *Service) Failing() ([]int64, error) {
	rows, err := s.Store.DB().Query(`SELECT DISTINCT person_id FROM alert_devices WHERE failed_at != '' ORDER BY person_id`)
	if err != nil {
		return nil, fmt.Errorf("alerts: read devices: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("alerts: read devices: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Service) stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func clip(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return string(r[:most-1]) + "…"
	}
	return text
}
