package monitor

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"homestead/internal/store"
)

// fakeKuma answers like the script: it diffs by key only.
type fakeKuma struct {
	monitors []kumaMonitor
	verified bool
	err      error
	modes    []string
	reports  []map[string]Report
	nextID   int64
}

func (f *fakeKuma) run(_ context.Context, stdin string) (string, error) {
	var req request
	if err := json.Unmarshal([]byte(stdin), &req); err != nil {
		return "", err
	}
	f.modes = append(f.modes, req.Mode)
	f.reports = append(f.reports, req.Reports)
	if f.err != nil {
		return "", f.err
	}
	write := req.Mode == modeSync && f.verified
	a := answer{OK: true, Version: "2.5.13", Verified: f.verified}
	want := map[string]bool{}
	have := map[string]bool{}
	for _, m := range f.monitors {
		have[m.Key] = true
	}
	for _, d := range req.Monitors {
		want[d.Key] = true
		if !have[d.Key] {
			a.Actions = append(a.Actions, Action{Op: "add", Key: d.Key, Name: d.Name, Done: write})
			if write {
				f.nextID++
				f.monitors = append(f.monitors, kumaMonitor{ID: f.nextID, Key: d.Key, Name: d.Name, Type: d.Type, Active: true, Status: kumaUp})
			}
		}
	}
	var left []kumaMonitor
	for _, m := range f.monitors {
		if m.Key != "" && !want[m.Key] {
			a.Actions = append(a.Actions, Action{Op: "remove", Key: m.Key, Name: m.Name, Done: write})
			if write {
				continue
			}
		}
		left = append(left, m)
	}
	f.monitors = left
	a.Monitors = left
	data, err := json.Marshal(a)
	return string(data), err
}

type fixture struct {
	*Service
	kuma       *fakeKuma
	now        time.Time
	installed  bool
	desired    []Target
	desiredErr error
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fixture{
		kuma:      &fakeKuma{verified: true, nextID: 10, monitors: []kumaMonitor{{ID: 3, Name: "My router", Type: "ping", Active: true, Status: kumaUp}}},
		now:       time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC),
		installed: true,
		desired:   []Target{Group(), {Key: "app:immich", Name: "Immich", Type: "http", URL: "http://immich-server:2283/"}},
	}
	f.Service = &Service{
		Store:     st,
		Run:       f.kuma.run,
		Now:       func() time.Time { return f.now },
		Installed: func() (bool, error) { return f.installed, nil },
		Desired:   func() ([]Target, error) { return f.desired, f.desiredErr },
	}
	return f
}

func (f *fixture) turn(t *testing.T, on bool) {
	t.Helper()
	p, err := f.Plan(t.Context(), on)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Apply(t.Context(), on, p.Digest, "owner"); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) status(t *testing.T) Status {
	t.Helper()
	st, err := f.Status()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func refs(st Status) []string {
	out := []string{}
	for _, m := range st.Monitors {
		out = append(out, m.Ref)
	}
	return out
}

func TestPlanChangesNothingAndApplyNeedsItsDigest(t *testing.T) {
	f := newFixture(t)
	p, err := f.Plan(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Actions) != 2 || len(p.Blockers) != 0 || len(f.kuma.monitors) != 1 || f.status(t).Enabled {
		t.Fatalf("plan = %+v, kuma = %+v", p, f.kuma.monitors)
	}
	f.desired = append(f.desired, Target{Key: "app:memos", Name: "Memos", Type: "http"})
	if err := f.Apply(t.Context(), true, p.Digest, "owner"); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("apply after a change = %v", err)
	}
	if len(f.kuma.monitors) != 1 || f.status(t).Enabled {
		t.Fatal("a refused plan changed something")
	}
}

func TestOnFollowsAppsAndOffRemovesOnlyOurs(t *testing.T) {
	f := newFixture(t)
	if err := f.Sync(t.Context()); err != nil || len(f.kuma.modes) != 0 {
		t.Fatalf("sync while off = %v, asked Kuma %v", err, f.kuma.modes)
	}
	f.turn(t, true)
	st := f.status(t)
	if !st.Enabled || !reflect.DeepEqual(refs(st), []string{"group", "app:immich", "kuma:3"}) || st.Monitors[2].Managed {
		t.Fatalf("status = %+v", st)
	}
	f.desired = append(f.desired[:1:1], Target{Key: "app:memos", Name: "Memos", Type: "http"})
	if err := f.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := refs(f.status(t)); !reflect.DeepEqual(got, []string{"group", "app:memos", "kuma:3"}) {
		t.Fatalf("after an app change: %v", got)
	}
	f.turn(t, false)
	st = f.status(t)
	if st.Enabled || len(st.Monitors) != 0 || st.Error != "" || len(f.kuma.monitors) != 1 || f.kuma.monitors[0].ID != 3 {
		t.Fatalf("off: %+v, kuma %+v", st, f.kuma.monitors)
	}
}

func TestSinceMovesOnlyWhenTheStateChanges(t *testing.T) {
	f := newFixture(t)
	f.turn(t, true)
	start := f.now
	f.now = f.now.Add(time.Minute)
	if err := f.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := f.status(t).Monitors[2]; !got.Since.Equal(start) {
		t.Fatalf("since moved without a change: %v", got.Since)
	}
	f.now = f.now.Add(time.Minute)
	f.kuma.monitors[0].Status = kumaDown
	f.kuma.monitors[0].Message = "timeout"
	if err := f.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := f.status(t).Monitors[2]; got.Status != StatusDown || got.Message != "timeout" || !got.Since.Equal(f.now) {
		t.Fatalf("down = %+v", got)
	}
}

func TestAFailedRunKeepsStatesAndMonitors(t *testing.T) {
	f := newFixture(t)
	f.turn(t, true)
	before := len(f.kuma.modes)
	f.desiredErr = errors.New("catalog unavailable")
	if err := f.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := f.status(t); len(f.kuma.modes) != before || len(st.Monitors) != 3 || !strings.Contains(st.Error, "catalog unavailable") {
		t.Fatalf("unreadable apps: %+v", st)
	}
	f.desiredErr, f.kuma.err = nil, errors.New("exit status 1")
	if err := f.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := f.status(t); len(st.Monitors) != 3 || !strings.HasPrefix(st.Error, "Uptime Kuma: ") {
		t.Fatalf("Kuma down: %+v", st)
	}
	f.kuma.err = nil
	if err := f.Sync(t.Context()); err != nil || f.status(t).Error != "" {
		t.Fatalf("recovered = %v, %q", err, f.status(t).Error)
	}
}

func TestUnverifiedVersionOnlyReads(t *testing.T) {
	f := newFixture(t)
	f.kuma.verified = false
	p, err := f.Plan(t.Context(), true)
	if err != nil || len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "2.5.13") {
		t.Fatalf("plan = %+v, %v", p, err)
	}
	f.turn(t, true)
	st := f.status(t)
	if st.Verified || len(st.Pending) != 2 || len(f.kuma.monitors) != 1 || !reflect.DeepEqual(refs(st), []string{"kuma:3"}) {
		t.Fatalf("status = %+v", st)
	}
}

func TestOffOnAnUnverifiedVersionSaysWhatStays(t *testing.T) {
	f := newFixture(t)
	f.turn(t, true)
	f.kuma.verified = false
	f.turn(t, false)
	st := f.status(t)
	if st.Enabled || len(st.Pending) != 0 || !strings.Contains(st.Error, "2 monitor(s) stay") {
		t.Fatalf("status = %+v", st)
	}
}

func TestNotInstalled(t *testing.T) {
	f := newFixture(t)
	f.installed = false
	p, err := f.Plan(t.Context(), true)
	if err != nil || len(p.Blockers) != 1 {
		t.Fatalf("plan = %+v, %v", p, err)
	}
	if err := f.Apply(t.Context(), true, p.Digest, "owner"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("apply = %v", err)
	}
	// Off always works, also after Kuma was removed.
	f.turn(t, false)
	if len(f.kuma.modes) != 0 {
		t.Fatalf("asked a Kuma that is not installed: %v", f.kuma.modes)
	}
}

func TestLoginAndUnreadableAnswers(t *testing.T) {
	login := Runner(func(context.Context, string) (string, error) { return `{"ok":false,"code":"login"}`, nil })
	if _, err := login.ask(t.Context(), modePlan, nil, nil); !errors.Is(err, ErrKuma) || !strings.Contains(err.Error(), "Homestead sign-in") {
		t.Fatalf("login = %v", err)
	}
	junk := Runner(func(context.Context, string) (string, error) { return "oops", nil })
	if _, err := junk.ask(t.Context(), modePlan, nil, nil); !errors.Is(err, ErrKuma) {
		t.Fatalf("junk = %v", err)
	}
}

func TestReportsGoAlongWithARunOnly(t *testing.T) {
	f := newFixture(t)
	f.desired = append(f.desired, Target{Key: "health:disk", Name: "Disk space", Type: "push"})
	disk, reportErr := Report{Text: "/ has 2 GiB left."}, error(nil)
	f.Reports = func(context.Context) (map[string]Report, error) {
		return map[string]Report{"health:disk": disk}, reportErr
	}
	before, err := f.Plan(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	disk = Report{Up: true}
	if after, err := f.Plan(t.Context(), true); err != nil || after.Digest != before.Digest {
		t.Fatalf("a measurement changed the plan: %v", err)
	}
	for _, r := range f.kuma.reports {
		if r != nil {
			t.Fatalf("a plan sent %v", r)
		}
	}
	f.turn(t, true)
	if got := f.kuma.reports[len(f.kuma.reports)-1]; !got["health:disk"].Up {
		t.Fatalf("reports = %v", got)
	}
	// Without measurements nothing is sent, so no monitor turns green by mistake.
	runs := len(f.kuma.modes)
	reportErr = errors.New("the container engine could not be asked")
	if err := f.Sync(t.Context()); err == nil && f.status(t).Error == "" {
		t.Fatal("the failure is not shown")
	}
	if len(f.kuma.modes) != runs {
		t.Fatal("Kuma was asked without measurements")
	}
}
