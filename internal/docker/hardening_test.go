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
