// Package monitor keeps Homestead's monitors in Uptime Kuma and reads every
// monitor's state back (S567, ADR-071). Homestead asks Kuma once a minute;
// Kuma never calls Homestead, and nothing here touches Kuma's database.
package monitor

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

//go:embed kuma.js
var script string

// Package is Uptime Kuma's catalog name; Container its one container.
const (
	Package   = "uptime-kuma"
	Container = "uptime-kuma-uptime-kuma"
)

// GroupKey is the group every managed monitor sits in.
const GroupKey = "group"

// Target is one monitor Homestead wants. Key is stable (app:immich,
// public:immich); the rest may change and Kuma follows.
type Target struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Type string `json:"type"`
	URL  string `json:"url,omitempty"`
	// Host is the Host header, so the app sees the name the edge sends.
	Host string `json:"host,omitempty"`
	// Accept are the HTTP codes that count as up, set when the monitor is
	// made; the owner may change them after.
	Accept []string `json:"accept,omitempty"`
}

// Report is what Homestead measured for one push monitor (S570). Text says
// what is wrong and can name containers, so it is for the owner only.
type Report struct {
	Up   bool   `json:"up"`
	Text string `json:"text,omitempty"`
}

// Group is the managed group monitor.
func Group() Target { return Target{Key: GroupKey, Name: "Homestead", Type: "group"} }

// Action is one change to a managed monitor: add, update or remove.
type Action struct {
	Op   string `json:"op"`
	Key  string `json:"key"`
	Name string `json:"name"`
	Done bool   `json:"done,omitempty"`
}

// Kuma's own status numbers; -1 is no check yet.
const (
	kumaDown        = 0
	kumaUp          = 1
	kumaPending     = 2
	kumaMaintenance = 3
)

type kumaMonitor struct {
	ID      int64  `json:"id"`
	Key     string `json:"key"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Active  bool   `json:"active"`
	Status  int    `json:"status"`
	Message string `json:"message"`
}

// status is the state in words.
func (m kumaMonitor) status() string {
	if !m.Active {
		return StatusPaused
	}
	switch m.Status {
	case kumaDown:
		return StatusDown
	case kumaUp:
		return StatusUp
	case kumaPending:
		return StatusChecking
	case kumaMaintenance:
		return StatusMaintenance
	}
	return StatusUnknown
}

// The states a monitor can be in. Checking is Kuma retrying a failed check.
const (
	StatusUp          = "up"
	StatusDown        = "down"
	StatusChecking    = "checking"
	StatusPaused      = "paused"
	StatusMaintenance = "maintenance"
	StatusUnknown     = "unknown"
)

type request struct {
	Mode     string            `json:"mode"`
	Monitors []Target          `json:"monitors"`
	Reports  map[string]Report `json:"reports,omitempty"`
}

// The script's modes: plan lists the changes, sync makes them. Both read
// every monitor's state.
const (
	modePlan = "plan"
	modeSync = "sync"
)

type answer struct {
	OK       bool          `json:"ok"`
	Code     string        `json:"code"`
	Error    string        `json:"error"`
	Version  string        `json:"version"`
	Verified bool          `json:"verified"`
	Actions  []Action      `json:"actions"`
	Monitors []kumaMonitor `json:"monitors"`
	Errors   []string      `json:"errors"`
}

// ErrKuma is a run Uptime Kuma did not answer; the text says why.
var ErrKuma = errors.New("uptime kuma")

// Runner runs the script with the request on stdin and returns its output.
type Runner func(ctx context.Context, stdin string) (string, error)

// runTimeout is longer than the script's own limit, so the script normally
// gets to say what went wrong.
const runTimeout = 60 * time.Second

// Exec runs the script in Kuma's container.
func Exec(ctx context.Context, stdin string) (string, error) {
	return execIn(ctx, Container, stdin)
}

func execIn(ctx context.Context, container, stdin string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "node", "-e", script)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		text := strings.TrimSpace(stderr.String())
		if len(text) > 300 {
			text = text[:300]
		}
		return "", fmt.Errorf("%w: %s", err, text)
	}
	return stdout.String(), nil
}

func (r Runner) ask(ctx context.Context, mode string, targets []Target, reports map[string]Report) (answer, error) {
	body, err := json.Marshal(request{Mode: mode, Monitors: targets, Reports: reports})
	if err != nil {
		return answer{}, err
	}
	text, err := r(ctx, string(body))
	if err != nil {
		return answer{}, fmt.Errorf("%w: it is not running or cannot be reached: %v", ErrKuma, err)
	}
	var a answer
	if err := json.Unmarshal([]byte(text), &a); err != nil {
		return answer{}, fmt.Errorf("%w: unreadable answer", ErrKuma)
	}
	if !a.OK {
		if a.Code == "login" {
			return a, fmt.Errorf("%w: it asks for its own login. Turn on Homestead sign-in for Uptime Kuma, so Homestead can manage its monitors", ErrKuma)
		}
		return a, fmt.Errorf("%w: %s", ErrKuma, a.Error)
	}
	return a, nil
}
