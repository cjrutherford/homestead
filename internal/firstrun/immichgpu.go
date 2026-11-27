package firstrun

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"homestead/internal/accel"
	"homestead/internal/catalog"
)

// restart restarts a container so it reads changed settings; stubbed in
// tests.
var restart = func(ctx context.Context, container string) error {
	if out, err := exec.CommandContext(ctx, "docker", "restart", container).CombinedOutput(); err != nil {
		return fmt.Errorf("restart %s: %w: %s", container, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ImmichTranscodeAccel returns the Immich ffmpeg.accel value for the
// GPU an approved plan granted the server service (S514). ok is false
// when the manifest is not Immich or the plan granted the server no
// video GPU, so nothing is written. The grant comes from the approved
// install plan (recorded in the stack's compose.yaml); the host is never
// detected again here.
func ImmichTranscodeAccel(m catalog.Manifest, grants []catalog.PlannedGPU) (string, bool) {
	if m.FirstRun == nil || m.FirstRun.Routine != catalog.FirstRunImmich {
		return "", false
	}
	for _, grant := range grants {
		if grant.Service != m.FirstRun.Service || grant.Use != catalog.GPUVideo {
			continue
		}
		switch accel.Kind(grant.Kind) {
		case accel.NVENC:
			return "nvenc", true
		case accel.VAAPI:
			return "vaapi", true
		case accel.QSV:
			return "qsv", true
		}
	}
	return "", false
}

// immichGPUScript merges ffmpeg.accel into Immich's stored system config
// (the system_metadata row the admin settings page edits), keeping every
// other key, the oauth block included. The same mechanism as the sign-in
// adapter in internal/appsso.
func immichGPUScript(accelType string) string {
	ffmpeg, _ := json.Marshal(map[string]any{"accel": accelType, "accelDecode": true})
	lit := "'" + strings.ReplaceAll(string(ffmpeg), "'", "''") + "'::jsonb"
	return "INSERT INTO system_metadata (key, value) VALUES ('system-config', jsonb_build_object('ffmpeg', " + lit + "))\n" +
		"ON CONFLICT (key) DO UPDATE SET value = jsonb_set(COALESCE(system_metadata.value, '{}'::jsonb), '{ffmpeg}',\n" +
		"  COALESCE(system_metadata.value->'ffmpeg', '{}'::jsonb) || " + lit + ");\n"
}

// ImmichGPU turns on Immich's hardware transcoding for the granted GPU
// and restarts the server so it reads the setting. It is a no-op when
// the plan granted the server no video GPU.
func ImmichGPU(ctx context.Context, m catalog.Manifest, grants []catalog.PlannedGPU) error {
	accelType, ok := ImmichTranscodeAccel(m, grants)
	if !ok {
		return nil
	}
	db := m.Database
	if db == nil || db.Kind != catalog.DatabasePostgres {
		return fmt.Errorf("firstrun: %s declares no postgres database", m.Name)
	}
	if _, err := execIn(ctx, m.Name+"-"+db.Service, immichGPUScript(accelType), "psql", "-q", "-v", "ON_ERROR_STOP=1",
		"--username", db.Username, "--dbname", db.Database); err != nil {
		return fmt.Errorf("firstrun: write Immich transcoding settings: %w", err)
	}
	return restart(ctx, m.Name+"-"+m.FirstRun.Service)
}
