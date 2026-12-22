package operation

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"homestead/internal/store"
)

func TestChanging(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r, s := NewRunner(st), New(st)
	release := make(chan struct{})
	step := []StepDef{{Name: "wait", Run: func(context.Context) error { <-release; return nil }}}
	check := func(app string, at time.Time, want bool) {
		t.Helper()
		if got, err := s.Changing(app, time.Minute, at); err != nil || got != want {
			t.Fatalf("changing(%s) = %v %v, want %v", app, got, err, want)
		}
	}
	op, err := r.Start(context.Background(), Definition{Type: "app.update", App: "immich", Steps: step}, "")
	if err != nil {
		t.Fatal(err)
	}
	check("immich", time.Now().Add(time.Hour), true) // running, however long
	check("memos", time.Now(), false)
	close(release)
	if _, err := r.Wait(context.Background(), op.ID); err != nil {
		t.Fatal(err)
	}
	check("immich", time.Now(), true) // settling
	check("immich", time.Now().Add(2*time.Minute), false)

	op, err = r.Start(context.Background(), Definition{Type: "caddy.deploy", Steps: step}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Wait(context.Background(), op.ID); err != nil {
		t.Fatal(err)
	}
	check("memos", time.Now(), true) // the edge serves every app
	op, err = r.Start(context.Background(), Definition{Type: "backup.audit", Steps: step}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Wait(context.Background(), op.ID); err != nil {
		t.Fatal(err)
	}
	check("memos", time.Now().Add(2*time.Minute), false)
}
