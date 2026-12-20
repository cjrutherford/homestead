package update

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Verification timing (ADR-069); variables so tests shorten them.
var (
	// healthTimeout bounds the wait for every service to be running and,
	// where a health check exists, healthy.
	healthTimeout = 5 * time.Minute
	// stabilityWindow is how long every service must then keep being
	// observed running and healthy; one bad observation fails at once.
	stabilityWindow = 30 * time.Second
	// pollInterval separates compose ps observations.
	pollInterval = 2 * time.Second
)

// psService is the compose-ps subset this unit reads.
type psService struct {
	Service string `json:"Service"`
	State   string `json:"State"`
	Health  string `json:"Health"`
}

func (s psService) label() string {
	if s.Health != "" {
		return fmt.Sprintf("%s=%s/%s", s.Service, s.State, s.Health)
	}
	return s.Service + "=" + s.State
}

// ready is running and, when a health check exists, healthy.
func (s psService) ready() bool {
	return s.State == "running" && (s.Health == "" || s.Health == "healthy")
}

// terminal is a state that will not recover on its own.
func (s psService) terminal() bool {
	return s.State == "exited" || s.State == "dead"
}

// observe reads compose ps once and reports whether the stack is ready,
// whether any service is in a terminal state, and the states seen. Every
// listed service counts, moved or not, because a database move breaks its
// dependents; every moved service must also be listed. Compose ps hides
// stopped containers by default, which also keeps one-shot init services
// that exited cleanly out of the check; a moved service that stopped is
// reported missing.
func observe(ctx context.Context, stackDir, project string, moves []ServiceUpdate) (ready, terminal bool, states string, err error) {
	out, err := execCompose(ctx, stackDir, project, "ps", "--format", "json")
	if err != nil {
		return false, false, "", fmt.Errorf("update: verify: %w", err)
	}
	ready = true
	listed := map[string]bool{}
	var labels []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var service psService
		if err := json.Unmarshal([]byte(line), &service); err != nil {
			return false, false, "", fmt.Errorf("update: verify decode: %w", err)
		}
		listed[service.Service] = true
		labels = append(labels, service.label())
		if !service.ready() {
			ready = false
		}
		if service.terminal() {
			terminal = true
		}
	}
	for _, move := range moves {
		if !listed[move.Service] {
			ready = false
			labels = append(labels, move.Service+"=missing")
		}
	}
	sort.Strings(labels)
	return ready, terminal, strings.Join(labels, ", "), nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// verifyHealthy proves the whole compose project is up after `up -d`,
// not a snapshot (ADR-069). It polls until every service runs and every
// declared health check passes (timeout healthTimeout; exited or dead
// services fail at once), then requires stabilityWindow of observations
// that all stay running and healthy, so a database that starts and then
// crash-loops is caught. Failures list the observed states.
func verifyHealthy(ctx context.Context, stackDir, project string, moves []ServiceUpdate) error {
	deadline := time.Now().Add(healthTimeout)
	for {
		ready, terminal, states, err := observe(ctx, stackDir, project, moves)
		if err != nil {
			return err
		}
		if ready {
			break
		}
		if terminal {
			return fmt.Errorf("update: services not running (%s)", states)
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("update: services not healthy within %s (%s)", healthTimeout, states)
		}
		if err := sleepCtx(ctx, pollInterval); err != nil {
			return err
		}
	}
	end := time.Now().Add(stabilityWindow)
	for time.Now().Before(end) {
		if err := sleepCtx(ctx, pollInterval); err != nil {
			return err
		}
		ready, _, states, err := observe(ctx, stackDir, project, moves)
		if err != nil {
			return err
		}
		if !ready {
			return fmt.Errorf("update: services became unhealthy within the %s stability window (%s)", stabilityWindow, states)
		}
	}
	return nil
}
