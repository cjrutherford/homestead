package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

var realComposePull = composePull

func TestMain(m *testing.M) {
	// No test reaches a real registry: pulls are a no-op unless a test
	// uses realPull.
	composePull = func(context.Context, string, string) error { return nil }
	m.Run()
}

// realPull restores the real composePull with instant delays and a
// stubbed composeRun answering with results in turn (last repeats).
func realPull(t *testing.T, results ...string) *[][]string {
	t.Helper()
	var calls [][]string
	oldPull, oldRun, oldSleep := composePull, composeRun, pullSleep
	composePull = realComposePull
	pullSleep = func(context.Context, time.Duration) error { return nil }
	composeRun = func(_ context.Context, _, _ string, args ...string) error {
		calls = append(calls, args)
		r := results[0]
		if len(results) > 1 {
			results = results[1:]
		}
		if r == "" {
			return nil
		}
		return errors.New(r)
	}
	t.Cleanup(func() { composePull, composeRun, pullSleep = oldPull, oldRun, oldSleep })
	return &calls
}

func TestPullRetriesThrottleThenSucceeds(t *testing.T) {
	calls := realPull(t, "error from registry: retry-after: 732µs, allowed: 44000/minute", "")
	if err := composePull(context.Background(), t.TempDir(), "immich"); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if len(*calls) != 2 || strings.Join((*calls)[0], " ") != "pull --quiet --policy missing --ignore-buildable" {
		t.Fatalf("calls = %v", *calls)
	}
}

func TestPullNoRetryOnPermanentError(t *testing.T) {
	calls := realPull(t, "Image ghcr.io/x/y:1 Error manifest unknown")
	err := composePull(context.Background(), t.TempDir(), "x")
	if err == nil || len(*calls) != 1 || !strings.Contains(err.Error(), "ghcr.io/x/y:1") {
		t.Fatalf("err = %v calls = %d", err, len(*calls))
	}
}

func TestPullGivesUpWithShortError(t *testing.T) {
	progress := strings.Repeat("abcdef123456: Downloading 1MB/9MB\n", 200)
	calls := realPull(t, progress+"Image ghcr.io/immich-app/immich-server:v1 Error toomanyrequests: slow down")
	err := composePull(context.Background(), t.TempDir(), "immich")
	if err == nil || len(*calls) != len(pullDelays)+1 {
		t.Fatalf("err = %v calls = %d", err, len(*calls))
	}
	if len(err.Error()) > 600 || strings.Contains(err.Error(), "Downloading") ||
		!strings.Contains(err.Error(), "rate-limiting") || !strings.Contains(err.Error(), "immich-server") {
		t.Fatalf("error not trimmed: %q", err)
	}
}

func TestTrimComposeOutput(t *testing.T) {
	out := strings.Repeat("abcdef123456: Pull complete\n", 100) + " Container x Started\nError: bind failed\n"
	if got := trimComposeOutput(out); got != "Error: bind failed" {
		t.Fatalf("got %q", got)
	}
}

func TestPullArgsSkipBuiltImages(t *testing.T) {
	calls := realPull(t, "")
	_ = composePull(context.Background(), t.TempDir(), "craft")
	args := strings.Join((*calls)[0], " ")
	if !strings.Contains(args, "--ignore-buildable") || !strings.Contains(args, "--policy missing") {
		t.Fatalf("local or craft images would be pulled: %v", *calls)
	}
}

// S521: a craft image that is not on the host fails once, with guidance to
// build it, instead of a registry error.
func TestPullMissingCraftImageExplains(t *testing.T) {
	calls := realPull(t, "Error response from daemon: pull access denied for homestead/craft-photocraft, repository does not exist or may require 'docker login'")
	err := composePull(context.Background(), t.TempDir(), "photocraft")
	if err == nil || len(*calls) != 1 {
		t.Fatalf("err = %v calls = %d", err, len(*calls))
	}
	if !strings.Contains(err.Error(), "homestead/craft-photocraft") || !strings.Contains(err.Error(), "built on this appliance") {
		t.Fatalf("unclear error: %q", err)
	}
}
