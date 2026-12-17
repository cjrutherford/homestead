package docker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Platform stacks Homestead writes carry no-new-privileges (S551, G-7).
func TestPlatformStacksNoNewPrivileges(t *testing.T) {
	cases := map[string]func(dir string) error{
		"caddy":     WriteStack,
		"headscale": func(dir string) error { return WriteHeadscaleStack(dir, "https://hs.example.lan") },
		"adguard":   WriteAdguardStack,
	}
	for name, write := range cases {
		dir := t.TempDir()
		if err := write(dir); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		body, err := os.ReadFile(filepath.Join(dir, "compose.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), "security_opt:\n      - no-new-privileges:true\n") {
			t.Errorf("%s compose lacks no-new-privileges:\n%s", name, body)
		}
	}
}

// Platform stacks drop every capability and add back only what they need
// (S557, G-7).
func TestPlatformStacksCapDrop(t *testing.T) {
	cases := map[string]struct {
		write func(dir string) error
		add   []string
	}{
		"caddy":     {WriteStack, []string{"NET_BIND_SERVICE", "DAC_OVERRIDE"}},
		"headscale": {func(dir string) error { return WriteHeadscaleStack(dir, "https://hs.example.lan") }, []string{"DAC_OVERRIDE"}},
		"adguard":   {WriteAdguardStack, []string{"NET_BIND_SERVICE", "NET_RAW", "DAC_OVERRIDE"}},
	}
	for name, c := range cases {
		dir := t.TempDir()
		if err := c.write(dir); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		body, err := os.ReadFile(filepath.Join(dir, "compose.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		want := "cap_drop:\n      - ALL\n    cap_add:\n"
		for _, cap := range c.add {
			want += "      - " + cap + "\n"
		}
		if !strings.Contains(string(body), want) {
			t.Errorf("%s compose lacks %q:\n%s", name, want, body)
		}
	}
}
