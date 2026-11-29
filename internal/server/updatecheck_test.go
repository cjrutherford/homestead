package server

import (
	"path/filepath"
	"testing"

	"homestead/internal/store"
	"homestead/internal/update"
)

func TestUpdateCheckRecording(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Nothing recorded: nothing ready, never invented.
	if got := updatesReady(st); len(got) != 0 {
		t.Fatalf("empty = %+v", got)
	}

	moves := update.UpdatePlan{Services: []update.ServiceUpdate{{Service: "web", Current: "1", Target: "example/web:2"}}}
	recordUpdateCheck(st, "demo", true, moves)
	recordUpdateCheck(st, "plain", true, update.UpdatePlan{}) // current: no entry
	got := updatesReady(st)
	if len(got) != 1 || got["demo"] == nil || got["demo"].Version != "2" || got["demo"].CheckedAt == "" {
		t.Fatalf("ready = %+v", got)
	}

	// Another package's later result (or failure, which records nothing)
	// leaves demo's record alone.
	recordUpdateCheck(st, "other", true, moves)
	if got := updatesReady(st); got["demo"] == nil || got["other"] == nil {
		t.Fatalf("isolation = %+v", got)
	}

	// A fresh check that finds it current clears the pill; uninstalling clears too.
	recordUpdateCheck(st, "demo", true, update.UpdatePlan{})
	recordUpdateCheck(st, "other", false, moves)
	if got := updatesReady(st); len(got) != 0 {
		t.Fatalf("cleared = %+v", got)
	}
}
