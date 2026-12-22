package alerts

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"homestead/internal/store"
)

type fixture struct {
	*Service
	t      *testing.T
	now    time.Time
	busy   map[string]bool
	grants map[int64]map[string]bool
	emails map[int64]string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &fixture{t: t, now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), busy: map[string]bool{}, grants: map[int64]map[string]bool{}, emails: map[int64]string{}}
	secrets := memSecrets{}
	clock := func() time.Time { return f.now }
	f.Service = &Service{Store: st, Now: clock, Push: &Push{Secrets: secrets, Now: clock},
		Mail: &Mail{Store: st, Secrets: secrets, Now: clock},
		Ntfy: &Ntfy{Store: st, Secrets: secrets, Address: func() (string, bool, error) { return "", false, nil },
			Exec: func(context.Context, string, ...string) (string, error) { return "", errors.New("no ntfy") }},
		Address:  func(p int64) (string, error) { return f.emails[p], nil },
		Grants:   func(p int64) (map[string]bool, error) { return f.grants[p], nil },
		Changing: func(s string) (bool, error) { return f.busy[s], nil }}
	return f
}

// set stores monitor states as pairs of ref and status and removes the rest.
func (f *fixture) set(pairs ...string) {
	f.t.Helper()
	if _, err := f.Store.DB().Exec(`DELETE FROM monitor_states`); err != nil {
		f.t.Fatal(err)
	}
	for i := 0; i < len(pairs); i += 2 {
		if _, err := f.Store.DB().Exec(`INSERT INTO monitor_states (ref, name, type, managed, status, since) VALUES (?, ?, 'http', 1, ?, '')`,
			pairs[i], "Title "+pairs[i], pairs[i+1]); err != nil {
			f.t.Fatal(err)
		}
	}
}

// run runs a minute later and returns the alerts raised, as subject=state.
func (f *fixture) run() []string {
	f.t.Helper()
	var last int64
	_ = f.Store.DB().QueryRow(`SELECT COALESCE(MAX(id), 0) FROM alert_events`).Scan(&last)
	f.now = f.now.Add(time.Minute)
	if err := f.Run(); err != nil {
		f.t.Fatal(err)
	}
	rows, err := f.Store.DB().Query(`SELECT subject || '=' || state FROM alert_events WHERE id > ? ORDER BY id`, last)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func (f *fixture) want(what string, want ...string) {
	f.t.Helper()
	got := f.run()
	if len(got) != len(want) {
		f.t.Fatalf("%s: alerts %v, want %v", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			f.t.Fatalf("%s: alerts %v, want %v", what, got, want)
		}
	}
}

func TestOneOutageIsOneAlertEachWay(t *testing.T) {
	f := newFixture(t)
	f.set("group", "up", "app:immich", "up", "public:immich", "up")
	f.want("all up")
	// The public check fails a minute before the app's own.
	f.set("group", "down", "app:immich", "checking", "public:immich", "down")
	f.want("app check not settled")
	f.set("group", "down", "app:immich", "down", "public:immich", "down")
	f.want("first sight")
	f.want("second sight", "immich=down")
	f.want("still down")
	f.set("app:immich", "up", "public:immich", "down")
	f.want("app back, public not yet")
	f.set("app:immich", "up", "public:immich", "up")
	f.want("first sight of up")
	f.want("back up", "immich=up")
	f.set("app:immich", "up", "public:immich", "down")
	f.want("public first sight")
	f.want("only the public address fails", "immich=unreachable")
}

func TestABlinkIsNotAnAlert(t *testing.T) {
	f := newFixture(t)
	f.set("app:immich", "up")
	f.want("up")
	f.set("app:immich", "down")
	f.want("down once")
	f.set("app:immich", "up")
	f.want("up again")
	f.set("app:immich", "down")
	f.want("a later blink starts over")
}

func TestAPauseStartsTheCountOver(t *testing.T) {
	f := newFixture(t)
	for _, between := range []string{"paused", "maintenance", "checking"} {
		f.set("app:immich", "up")
		f.want("up before " + between)
		f.set("app:immich", "down")
		f.want("down once before " + between)
		f.set("app:immich", between)
		f.want(between)
		f.set("app:immich", "down")
		f.want("down once after " + between)
	}
	f.want("down twice in a row", "immich=down")
	f.set("app:immich", "paused")
	f.want("paused")
	f.set("app:immich", "up")
	f.want("up once")
	f.want("still told after the pause", "immich=up")
}

func TestAlertsWaitForAnOperation(t *testing.T) {
	f := newFixture(t)
	f.set("app:immich", "up", "app:memos", "up")
	f.want("up")
	f.busy["immich"] = true
	f.set("app:immich", "down", "app:memos", "up")
	f.want("held 1")
	began := f.now
	f.want("held 2")
	f.busy["immich"] = false
	f.want("still down when it ends", "immich=down")
	v, err := f.View(Owner)
	if err != nil || len(v.Recent) != 1 || !v.Recent[0].At.Equal(began) {
		t.Fatalf("the alert must say when it began (%s): %+v %v", began, v.Recent, err)
	}
	// Down and up within an operation says nothing.
	f.busy["memos"] = true
	f.set("app:immich", "down", "app:memos", "down")
	f.want("memos held 1")
	f.want("memos held 2")
	f.set("app:immich", "down", "app:memos", "up")
	f.busy["memos"] = false
	f.want("back before it ended")
	f.want("quiet")
}

func TestPausedAndRemovedSayNothing(t *testing.T) {
	f := newFixture(t)
	f.set("app:immich", "down", "kuma:3", "up")
	f.want("down from the start 1")
	f.want("down from the start 2", "immich=down")
	f.set("app:immich", "paused", "kuma:3", "maintenance")
	f.want("paused 1")
	f.want("paused 2")
	f.set("kuma:3", "up")
	f.want("removed 1")
	f.want("removed 2")
	if v, _ := f.View(Owner); len(v.Choices) != 1 || v.Choices[0].Subject != "kuma:3" {
		t.Fatalf("a removed app is no longer a choice: %+v", v.Choices)
	}
}

func TestChoicesFollowAccess(t *testing.T) {
	f := newFixture(t)
	f.grants[4] = map[string]bool{"immich": true}
	f.set("app:immich", "down", "app:memos", "down", "app:authentik", "up")
	f.run()
	f.run()
	if err := f.Set(4, "immich", true); err != nil {
		t.Fatal(err)
	}
	if err := f.Set(4, "memos", true); !errors.Is(err, ErrNoAccess) {
		t.Fatalf("memos: %v", err)
	}
	if err := f.Set(Owner, "ghost", true); !errors.Is(err, ErrNoSubject) {
		t.Fatalf("ghost: %v", err)
	}
	v, err := f.View(4)
	if err != nil || len(v.Choices) != 1 || len(v.Recent) != 1 || v.Recent[0].Title != "Title app:immich" {
		t.Fatalf("person: %+v %v", v, err)
	}
	// Losing the app ends its alerts at once, whatever was chosen.
	f.grants[4] = nil
	if v, _ = f.View(4); len(v.Choices) != 0 || len(v.Recent) != 0 {
		t.Fatalf("after losing access: %+v", v)
	}
	if err := f.Set(Owner, "memos", false); err != nil {
		t.Fatal(err)
	}
	if v, _ = f.View(Owner); len(v.Choices) != 3 || len(v.Recent) != 1 || v.Recent[0].Subject != "immich" {
		t.Fatalf("owner: %+v", v)
	}
}

func TestOldEventsGo(t *testing.T) {
	f := newFixture(t)
	f.set("app:immich", "down")
	f.run()
	f.run()
	f.now = f.now.Add(8 * 24 * time.Hour)
	if v, _ := f.View(Owner); len(v.Recent) != 0 {
		t.Fatalf("a week-old alert is still recent: %+v", v.Recent)
	}
	f.now = f.now.Add(30 * 24 * time.Hour)
	f.run()
	var n int
	if err := f.Store.DB().QueryRow(`SELECT COUNT(*) FROM alert_events`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d events kept, %v", n, err)
	}
}

func TestServerHealthHasItsOwnWordsAndStaysWithTheOwner(t *testing.T) {
	f := newFixture(t)
	f.grants[7] = map[string]bool{"immich": true}
	f.set("health:disk", "up", "container:plex", "up")
	f.run()
	f.set("health:disk", "down", "container:plex", "down")
	f.run()
	if got := f.run(); len(got) != 2 || !slices.Contains(got, "health:disk=attention") || !slices.Contains(got, "container:plex=down") {
		t.Fatalf("alerts = %v", got)
	}
	f.set("health:disk", "up", "container:plex", "up")
	f.run()
	if got := f.run(); len(got) != 2 || !slices.Contains(got, "health:disk=fine") || !slices.Contains(got, "container:plex=up") {
		t.Fatalf("alerts = %v", got)
	}
	view, err := f.View(7)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Recent) != 0 || len(view.Choices) != 0 {
		t.Fatalf("a person sees %+v", view)
	}
}
