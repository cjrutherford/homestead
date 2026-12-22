package monitor

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"homestead/internal/store"
)

// Interval is how often Homestead syncs and reads Kuma.
const Interval = time.Minute

// Service owns the monitoring switch, the sync and the last known states.
type Service struct {
	Store *store.Store
	// Desired lists the monitors that should exist. An error stops the run:
	// a set that could not be read in full must never remove monitors.
	Desired func() ([]Target, error)
	// Reports measures the push monitors; nil when there are none. They are
	// kept out of Desired, so a plan's digest does not change with them.
	Reports func(ctx context.Context) (map[string]Report, error)
	// Installed reports whether Uptime Kuma is installed.
	Installed func() (bool, error)
	Run       Runner
	Now       func() time.Time
	// Saved runs after new states are stored; alerts are raised there.
	Saved func() error

	mu sync.Mutex // one run at a time
}

// Monitor is one monitor's last known state. Ref is the managed key, or
// kuma:<id> for one the owner made. Message can hold an address or an error
// text, so it is for the owner only.
type Monitor struct {
	Ref     string    `json:"ref"`
	Name    string    `json:"name"`
	Type    string    `json:"type"`
	Managed bool      `json:"managed"`
	Status  string    `json:"status"`
	Message string    `json:"message"`
	Since   time.Time `json:"since"`
}

// Status is the switch, the last run and every monitor.
type Status struct {
	Enabled   bool `json:"enabled"`
	Installed bool `json:"installed"`
	// KumaVersion is the running version at the last run. While Verified is
	// false Homestead reads states but Pending changes wait.
	KumaVersion string     `json:"kuma_version"`
	Verified    bool       `json:"verified"`
	Pending     []Action   `json:"pending"`
	SyncedAt    *time.Time `json:"synced_at"`
	Error       string     `json:"error,omitempty"`
	Monitors    []Monitor  `json:"monitors"`
}

// Plan is what turning monitoring on or off changes in Kuma.
type Plan struct {
	Enabled  bool     `json:"enabled"`
	Changes  []string `json:"changes"`
	Actions  []Action `json:"actions"`
	Monitors []Target `json:"monitors"`
	Warnings []string `json:"warnings"`
	// Blockers must be solved before the plan can be approved.
	Blockers []string `json:"blockers"`
	Digest   string   `json:"digest"`
}

// The refusals Apply can return.
var (
	ErrPlanChanged = errors.New("the plan changed since it was reviewed; review it again")
	ErrBlocked     = errors.New("monitoring cannot be turned on")
)

func (s *Service) load() (Status, error) {
	st := Status{Verified: true, Pending: []Action{}, Monitors: []Monitor{}}
	var synced, pending string
	err := s.Store.DB().QueryRow(`SELECT enabled, synced_at, kuma_version, verified, pending, error FROM monitoring WHERE id = 1`).
		Scan(&st.Enabled, &synced, &st.KumaVersion, &st.Verified, &pending, &st.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("monitor: read: %w", err)
	}
	if err := json.Unmarshal([]byte(pending), &st.Pending); err != nil {
		return st, fmt.Errorf("monitor: read pending changes: %w", err)
	}
	if t, err := time.Parse(time.RFC3339, synced); err == nil {
		st.SyncedAt = &t
	}
	return st, nil
}

// Status reads the stored state; it does not call Kuma.
func (s *Service) Status() (Status, error) {
	st, err := s.load()
	if err != nil {
		return st, err
	}
	if st.Installed, err = s.Installed(); err != nil {
		return st, err
	}
	rows, err := s.Store.DB().Query(`SELECT ref, name, type, managed, status, message, since FROM monitor_states ORDER BY managed DESC, name, ref`)
	if err != nil {
		return st, fmt.Errorf("monitor: read states: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var m Monitor
		var since string
		if err := rows.Scan(&m.Ref, &m.Name, &m.Type, &m.Managed, &m.Status, &m.Message, &since); err != nil {
			return st, fmt.Errorf("monitor: read states: %w", err)
		}
		m.Since, _ = time.Parse(time.RFC3339, since)
		st.Monitors = append(st.Monitors, m)
	}
	return st, rows.Err()
}

// Plan previews turning monitoring on or off. It changes nothing.
func (s *Service) Plan(ctx context.Context, enable bool) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.plan(ctx, enable)
}

func (s *Service) plan(ctx context.Context, enable bool) (Plan, error) {
	p := Plan{Enabled: enable, Changes: []string{}, Actions: []Action{}, Monitors: []Target{}, Warnings: []string{}, Blockers: []string{}}
	installed, err := s.Installed()
	if err != nil {
		return p, err
	}
	if enable {
		if p.Monitors, err = s.Desired(); err != nil {
			return p, err
		}
	}
	switch {
	case !installed && enable:
		p.Blockers = append(p.Blockers, "Uptime Kuma is not installed. Install it from the catalog first.")
	case installed:
		a, err := s.Run.ask(ctx, modePlan, p.Monitors, nil)
		switch {
		case err != nil && enable:
			p.Blockers = append(p.Blockers, sentence(err))
		case err != nil:
			p.Warnings = append(p.Warnings, sentence(err)+" Homestead stops checking now, but its monitors stay in Uptime Kuma until you turn this off again while it is running.")
		default:
			p.Actions = append(p.Actions, a.Actions...)
			if !a.Verified && len(a.Actions) > 0 {
				p.Warnings = append(p.Warnings, unverifiedText(a.Version))
			}
		}
	}
	if enable {
		p.Changes = append(p.Changes,
			"Homestead adds the monitors below to Uptime Kuma and checks their state once a minute.",
			"When you install, publish or remove an app, its monitors follow without another approval.",
			"Other containers on this server get a monitor after they have run for ten minutes, and lose it when they are removed.",
			"Monitors you made yourself are not changed.")
	} else {
		p.Changes = append(p.Changes,
			"Homestead removes the monitors it added, with their history, and stops checking.",
			"Monitors you made yourself stay.")
	}
	p.Digest = p.digest()
	return p, nil
}

func (p Plan) digest() string {
	p.Digest = ""
	data, _ := json.Marshal(p)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func unverifiedText(version string) string {
	return fmt.Sprintf("Uptime Kuma %s has not been checked with Homestead. Homestead still reads its monitors, but changes wait for a Homestead update.", version)
}

// sentence turns an error into text for the owner.
func sentence(err error) string {
	text := strings.TrimSuffix(err.Error(), ".")
	if rest, ok := strings.CutPrefix(text, ErrKuma.Error()+": "); ok {
		text = "Uptime Kuma: " + rest
	}
	return text + "."
}

// Apply approves the plan with this digest, saves the switch and runs once.
// A failed run is kept in the status: the switch is still saved.
func (s *Service) Apply(ctx context.Context, enable bool, digest, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.plan(ctx, enable)
	if err != nil {
		return err
	}
	if p.Digest != digest {
		return ErrPlanChanged
	}
	if len(p.Blockers) > 0 {
		return fmt.Errorf("%w: %s", ErrBlocked, strings.Join(p.Blockers, " "))
	}
	if _, err := s.Store.DB().Exec(`INSERT INTO monitoring (id, enabled, actor, updated_at) VALUES (1, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET enabled = excluded.enabled, actor = excluded.actor, updated_at = excluded.updated_at`,
		enable, actor, s.stamp()); err != nil {
		return fmt.Errorf("monitor: save: %w", err)
	}
	if enable {
		return s.sync(ctx)
	}
	return s.stop(ctx)
}

// Sync does one run: bring Homestead's monitors in line, then store every
// monitor's state. It does nothing while monitoring is off.
func (s *Service) Sync(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.load()
	if err != nil || !st.Enabled {
		return err
	}
	return s.sync(ctx)
}

func (s *Service) sync(ctx context.Context) error {
	installed, err := s.Installed()
	if err != nil {
		return s.failed(err)
	}
	if !installed {
		return s.failed(errors.New("Uptime Kuma is not installed"))
	}
	targets, err := s.Desired()
	if err != nil {
		return s.failed(err)
	}
	var reports map[string]Report
	if s.Reports != nil {
		if reports, err = s.Reports(ctx); err != nil {
			return s.failed(err)
		}
	}
	a, err := s.Run.ask(ctx, modeSync, targets, reports)
	if err != nil {
		return s.failed(err)
	}
	return s.save(a, a.Monitors)
}

// stop removes Homestead's monitors and forgets the states.
func (s *Service) stop(ctx context.Context) error {
	var a answer
	installed, err := s.Installed()
	if err == nil && installed {
		a, err = s.Run.ask(ctx, modeSync, []Target{}, nil)
	}
	if err != nil {
		a.Errors = append(a.Errors, sentence(err))
	} else if !a.Verified && len(a.Actions) > 0 {
		a.Errors = append(a.Errors, fmt.Sprintf("%d monitor(s) stay in Uptime Kuma %s, which has not been checked with Homestead. Remove them there, or turn this off again after a Homestead update.", len(a.Actions), a.Version))
		a.Actions = nil
	}
	return s.save(a, nil)
}

// failed records why a run failed. The last states stay, with their age.
func (s *Service) failed(err error) error {
	if _, dbErr := s.Store.DB().Exec(`UPDATE monitoring SET error = ? WHERE id = 1`, sentence(err)); dbErr != nil {
		return fmt.Errorf("monitor: save: %w", dbErr)
	}
	return nil
}

func (s *Service) save(a answer, monitors []kumaMonitor) error {
	pending := []Action{}
	if !a.Verified {
		pending = append(pending, a.Actions...)
	}
	waiting, err := json.Marshal(pending)
	if err != nil {
		return err
	}
	tx, err := s.Store.DB().Begin()
	if err != nil {
		return fmt.Errorf("monitor: save: %w", err)
	}
	defer tx.Rollback() // no-op after Commit
	now := s.stamp()
	if _, err := tx.Exec(`UPDATE monitoring SET synced_at = ?, kuma_version = ?, verified = ?, pending = ?, error = ? WHERE id = 1`,
		now, a.Version, a.Verified || a.Version == "", string(waiting), strings.Join(a.Errors, " ")); err != nil {
		return fmt.Errorf("monitor: save: %w", err)
	}
	keep := map[string]bool{}
	for _, m := range monitors {
		ref := m.Key
		if ref == "" {
			ref = fmt.Sprintf("kuma:%d", m.ID)
		}
		keep[ref] = true
		if _, err := tx.Exec(`INSERT INTO monitor_states (ref, name, type, managed, status, message, since) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(ref) DO UPDATE SET name = excluded.name, type = excluded.type, managed = excluded.managed, message = excluded.message,
				since = CASE WHEN monitor_states.status = excluded.status THEN monitor_states.since ELSE excluded.since END,
				status = excluded.status`,
			ref, m.Name, m.Type, m.Key != "", m.status(), m.Message, now); err != nil {
			return fmt.Errorf("monitor: save states: %w", err)
		}
	}
	rows, err := tx.Query(`SELECT ref FROM monitor_states`)
	if err != nil {
		return fmt.Errorf("monitor: save states: %w", err)
	}
	var gone []string
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			rows.Close()
			return fmt.Errorf("monitor: save states: %w", err)
		}
		if !keep[ref] {
			gone = append(gone, ref)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("monitor: save states: %w", err)
	}
	for _, ref := range gone {
		if _, err := tx.Exec(`DELETE FROM monitor_states WHERE ref = ?`, ref); err != nil {
			return fmt.Errorf("monitor: save states: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("monitor: save: %w", err)
	}
	if s.Saved != nil {
		return s.Saved()
	}
	return nil
}

func (s *Service) stamp() string { return s.Now().UTC().Format(time.RFC3339) }

// Loop syncs every Interval until ctx ends. It records no operations: a run
// a minute would bury the owner's history. Failures are in the status;
// warn gets only errors that could not be saved there.
func (s *Service) Loop(ctx context.Context, warn func(error)) {
	tick := time.NewTicker(Interval)
	defer tick.Stop()
	for {
		if err := s.Sync(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
