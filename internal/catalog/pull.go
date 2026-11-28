package catalog

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// pullDelays are the waits between pull attempts (S515): five attempts in
// all. Tests replace it with zero delays.
var pullDelays = []time.Duration{10 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute}

// pullSleep waits for d or the context, stubbed in tests.
var pullSleep = func(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// composePull pulls a stack's missing registry images, retrying throttling
// and transient network errors. --policy missing skips images already on
// the host, as `up` did before S515: craft images are built on the
// appliance (no compose build: section, so --ignore-buildable alone does
// not skip them) and must never be fetched from a registry (S521).
// --quiet keeps progress out of the error.
// Stubbed in tests.
var composePull = func(ctx context.Context, dir, project string) error {
	defer lockProject(project)()
	var err error
	for attempt := 0; ; attempt++ {
		err = composeRun(ctx, dir, project, "pull", "--quiet", "--policy", "missing", "--ignore-buildable")
		if err == nil || !transientPullError(err.Error()) || attempt >= len(pullDelays) {
			break
		}
		if serr := pullSleep(ctx, pullDelays[attempt]); serr != nil {
			return serr
		}
	}
	if err != nil {
		return explainPullError(err)
	}
	return nil
}

var transientMarkers = []string{
	"toomanyrequests", "retry-after", "429", "tls handshake timeout", "i/o timeout",
	"connection reset", "unexpected eof", "502", "503", "504",
}

// transientPullError reports registry throttling or a transient network
// failure worth retrying; anything else (manifest unknown, unauthorized)
// fails at once.
func transientPullError(msg string) bool {
	msg = strings.ToLower(msg)
	for _, m := range transientMarkers {
		if strings.Contains(msg, m) {
			return true
		}
	}
	return false
}

// craftImagePrefix names images the craft operation builds locally.
const craftImagePrefix = "homestead/craft-"

var pullImageRe = regexp.MustCompile(`Image (\S+) (?:Error|Pulling)|pull access denied for ([^\s,]+)|manifest for (\S+) not found`)

// explainPullError shortens a failed pull to the image, the last
// meaningful line and a plain explanation.
func explainPullError(err error) error {
	msg := err.Error()
	image := ""
	if m := pullImageRe.FindStringSubmatch(msg); m != nil {
		for _, g := range m[1:] {
			if g != "" {
				image = g
			}
		}
	}
	last := msg
	if lines := meaningfulLines(msg, 1); len(lines) > 0 {
		last = lines[0]
	}
	what := "image pull failed"
	if image != "" {
		what = "pulling " + image + " failed"
	}
	hint := "check the image name and registry access"
	if strings.HasPrefix(image, craftImagePrefix) || strings.Contains(msg, craftImagePrefix) {
		hint = "craft images are built on this appliance, not downloaded; build the craft app first, then install again"
	} else if transientPullError(msg) {
		hint = "the registry is rate-limiting or unreachable; try again in a few minutes"
	}
	return fmt.Errorf("catalog: %s: %s (%s)", what, clip(last, 300), hint)
}

var progressRe = regexp.MustCompile(`(?i)(?:Container|Network|Volume)\s+\S+\s+(?:Started|Created|Running|Healthy|Creating|Starting|Waiting|Removed)\b|\b(?:Pulling fs layer|Waiting|Downloading|Extracting|Verifying Checksum|Download complete|Pull complete|Already exists)\b`)

// meaningfulLines returns up to the last n non-progress, non-empty lines.
func meaningfulLines(out string, n int) []string {
	var keep []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || progressRe.MatchString(line) {
			continue
		}
		keep = append(keep, line)
	}
	if len(keep) > n {
		keep = keep[len(keep)-n:]
	}
	return keep
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// trimComposeOutput drops pull/start progress lines and keeps the last
// few meaningful ones, so stored operation errors stay short.
func trimComposeOutput(out string) string {
	return clip(strings.Join(meaningfulLines(out, 6), "\n"), 1200)
}
