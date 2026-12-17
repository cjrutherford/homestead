package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homestead/internal/imageref"
)

type fake struct{ fail map[string]bool }

func (f fake) ResolveDigest(image string) (string, error) {
	if f.fail[image] {
		return "", errors.New("registry status 500")
	}
	return "sha256:" + strings.Repeat("a", 64), nil
}

const manifest = `name: demo
services:
  # the app
  - name: web
    image: example/web:1.0.0
    gpuimages:
      nvidia: example/web:1.0.0-cuda
  - name: db
    image: docker.io/library/postgres:16@sha256:` + "0000000000000000000000000000000000000000000000000000000000000000" + `
  - name: craft
    image: homestead/craft-demo:0.1.0
  - name: bad
    image: example/gone:9
`

func TestPinsManifestsAndReportsFailures(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.yaml")
	if err := os.WriteFile(path, []byte(manifest), 0o640); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	failed, err := run(dir, fake{fail: map[string]bool{"example/gone:9": true}}, &out, &errOut)
	if err != nil || failed != 1 {
		t.Fatalf("failed = %d, err = %v", failed, err)
	}
	raw, _ := os.ReadFile(path)
	got := string(raw)
	d := "@sha256:" + strings.Repeat("a", 64)
	for _, want := range []string{
		"image: example/web:1.0.0" + d, "nvidia: example/web:1.0.0-cuda" + d,
		"image: docker.io/library/postgres:16" + d, "# the app", "image: homestead/craft-demo:0.1.0\n",
		"image: example/gone:9\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if !strings.Contains(errOut.String(), "example/gone:9") {
		t.Fatalf("failure not reported: %q", errOut.String())
	}
	// Idempotent: a second run changes nothing.
	out.Reset()
	if failed, err := run(dir, fake{}, &out, &errOut); err != nil || failed != 0 {
		t.Fatalf("second run failed = %d err = %v", failed, err)
	}
	again, _ := os.ReadFile(path)
	if !strings.Contains(string(again), "example/gone:9"+d) {
		// the unresolved image resolves now with a working registry
		t.Fatalf("second run:\n%s", again)
	}
	if _, err := imageref.Parse("example/web:1.0.0" + d); err != nil {
		t.Fatal(err)
	}
}
