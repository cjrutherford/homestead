package firstrun

import (
	"context"
	"strings"
	"testing"

	"homestead/internal/catalog"
)

func immichGPUManifest() catalog.Manifest {
	return catalog.Manifest{
		Name:     "immich",
		FirstRun: &catalog.FirstRun{Routine: catalog.FirstRunImmich, Service: "server"},
		Database: &catalog.DatabaseBackup{Service: "database", Kind: catalog.DatabasePostgres, Database: "immich", Username: "immich"},
	}
}

func TestImmichGPUSkippedWhenNothingGranted(t *testing.T) {
	oldExec, oldRestart := execIn, restart
	defer func() { execIn, restart = oldExec, oldRestart }()
	execIn = func(context.Context, string, string, ...string) (string, error) {
		t.Fatal("psql ran without a grant")
		return "", nil
	}
	restart = func(context.Context, string) error { t.Fatal("restart without a grant"); return nil }
	m := immichGPUManifest()
	for _, grants := range [][]catalog.PlannedGPU{
		nil,
		{{Service: "machine-learning", Kind: "nvenc", Use: catalog.GPUCompute}},
		{{Service: "server", Kind: "none", Use: catalog.GPUVideo}},
	} {
		if err := ImmichGPU(context.Background(), m, grants); err != nil {
			t.Fatal(err)
		}
	}
	other := immichGPUManifest()
	other.FirstRun.Routine = catalog.FirstRunJellyfin
	if err := ImmichGPU(context.Background(), other, []catalog.PlannedGPU{{Service: "server", Kind: "nvenc", Use: catalog.GPUVideo}}); err != nil {
		t.Fatal(err)
	}
}

func TestImmichGPUMergesFFmpegKeepingOAuth(t *testing.T) {
	oldExec, oldRestart := execIn, restart
	defer func() { execIn, restart = oldExec, oldRestart }()
	var container, script string
	var args []string
	var restarted []string
	execIn = func(_ context.Context, c, stdin string, a ...string) (string, error) {
		container, script, args = c, stdin, a
		return "", nil
	}
	restart = func(_ context.Context, c string) error { restarted = append(restarted, c); return nil }
	for kind, want := range map[string]string{"nvenc": "nvenc", "vaapi": "vaapi", "qsv": "qsv"} {
		restarted = nil
		err := ImmichGPU(context.Background(), immichGPUManifest(), []catalog.PlannedGPU{{Service: "server", Kind: kind, Use: catalog.GPUVideo}})
		if err != nil {
			t.Fatal(err)
		}
		if container != "immich-database" || args[0] != "psql" || !strings.Contains(strings.Join(args, " "), "--username immich --dbname immich") {
			t.Fatalf("exec = %s %v", container, args)
		}
		if !strings.Contains(script, `{"accel":"`+want+`","accelDecode":true}`) {
			t.Fatalf("script:\n%s", script)
		}
		// Merge semantics: only the ffmpeg key is replaced, so oauth and
		// every other key survive; the row is created when missing.
		for _, part := range []string{"INSERT INTO system_metadata", "ON CONFLICT (key) DO UPDATE SET value = jsonb_set(COALESCE(system_metadata.value, '{}'::jsonb), '{ffmpeg}'",
			"COALESCE(system_metadata.value->'ffmpeg', '{}'::jsonb) ||"} {
			if !strings.Contains(script, part) {
				t.Fatalf("missing %q in:\n%s", part, script)
			}
		}
		if strings.Contains(script, "oauth") {
			t.Fatalf("script touches oauth:\n%s", script)
		}
		if len(restarted) != 1 || restarted[0] != "immich-server" {
			t.Fatalf("restarted = %v", restarted)
		}
	}
}
