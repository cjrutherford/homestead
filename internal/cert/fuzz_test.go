package cert

import (
	"testing"
	"time"
)

// FuzzParseRetryAfter: never panics, and the delay is always within
// [0, MaxRetryAfter] (S535 found 10000000000 overflowing negative).
func FuzzParseRetryAfter(f *testing.F) {
	for _, s := range []string{"", "0", "120", "-5", "Wed, 21 Oct 2026 07:28:00 GMT", "garbage", "9223372036854775807"} {
		f.Add(s)
	}
	now := time.Date(2026, 10, 21, 7, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 1<<12 {
			t.Skip()
		}
		if got := parseRetryAfter(s, now); got < 0 || got > MaxRetryAfter {
			t.Fatalf("parseRetryAfter(%q) = %s, outside [0, %s]", s, got, MaxRetryAfter)
		}
	})
}
