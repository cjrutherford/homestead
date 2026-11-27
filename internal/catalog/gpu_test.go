package catalog

import (
	"strings"
	"testing"

	"homestead/internal/accel"
	"homestead/internal/storage"
)

func jellyfinGPUPlan(t *testing.T, acc accel.Acceleration) InstallPlan {
	t.Helper()
	manifest, err := repoCatalog(t).Get("jellyfin")
	if err != nil {
		t.Fatal(err)
	}
	host := installHost()
	host.Accel = acc
	plan, err := PlanInstall(InstallRequest{Manifest: manifest, Host: host, Domain: "lan",
		ContainerPorts: map[string]int{"jellyfin": 8096},
		Storage:        map[storage.Class]string{storage.ClassApplication: "/mnt/data", storage.ClassBulk: "/mnt/bulk"}})
	if err != nil {
		t.Fatalf("PlanInstall: %v", err)
	}
	return plan
}

func seedFor(plan InstallPlan, suffix string) (PlannedSeed, bool) {
	for _, seed := range plan.Seeds {
		if strings.HasSuffix(seed.Target, suffix) {
			return seed, true
		}
	}
	return PlannedSeed{}, false
}

func TestComposeGPUGolden(t *testing.T) {
	manifest := validManifest()
	manifest.Services[0].GPU = GPUVideo
	gen := func(acc accel.Acceleration) string {
		t.Helper()
		files, err := Generate(manifest, Generation{Services: []ServiceGeneration{{Service: "jellyfin", GPU: acc}}})
		if err != nil {
			t.Fatal(err)
		}
		return files.ComposeYAML
	}
	nvidia := gen(accel.Acceleration{Kind: accel.NVENC, Devices: []string{"/dev/nvidia0"}})
	for _, want := range []string{`    deploy:
      resources:
        reservations:
          devices:
            - driver: nvidia
              count: all
              capabilities:
                - gpu
                - video
                - compute
                - utility
`} {
		if !strings.Contains(nvidia, want) {
			t.Fatalf("nvidia compose:\n%s", nvidia)
		}
	}
	if strings.Contains(nvidia, "runtime:") || strings.Contains(nvidia, "devices:\n      - /dev") {
		t.Fatalf("nvidia compose has runtime or device paths:\n%s", nvidia)
	}
	vaapi := gen(accel.Acceleration{Kind: accel.VAAPI,
		Devices: []string{"/dev/dri/renderD129", "/dev/dri/renderD128"}, GIDs: []uint32{992, 44, 992}})
	want := `    devices:
      - /dev/dri/renderD128:/dev/dri/renderD128
      - /dev/dri/renderD129:/dev/dri/renderD129
    group_add:
      - "44"
      - "992"
`
	if !strings.Contains(vaapi, want) || strings.Contains(vaapi, "deploy:") {
		t.Fatalf("vaapi compose:\n%s", vaapi)
	}
	if gen(accel.Acceleration{Kind: accel.VAAPI, Devices: []string{"/dev/dri/renderD128"}}) != gen(accel.Acceleration{Kind: accel.VAAPI, Devices: []string{"/dev/dri/renderD128"}}) {
		t.Fatal("output must be deterministic")
	}
	none := gen(accel.Acceleration{Kind: accel.None})
	if strings.Contains(none, "devices:") || strings.Contains(none, "group_add") || strings.Contains(none, "deploy:") {
		t.Fatalf("none compose:\n%s", none)
	}
	// A service that does not declare gpu never gets devices.
	manifest.Services[0].GPU = ""
	if out := gen(accel.Acceleration{Kind: accel.NVENC}); strings.Contains(out, "deploy:") {
		t.Fatalf("undeclared service got a GPU:\n%s", out)
	}
}

func TestGPUValidation(t *testing.T) {
	m := validManifest()
	m.Services[0].GPU = "compute"
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "gpu") {
		t.Fatalf("gpu compute = %v", err)
	}
	m.Services[0].GPU = GPUVideo
	if err := m.Validate(); err != nil {
		t.Fatalf("gpu video: %v", err)
	}
	m = validManifest()
	m.Seeds = []Seed{{Service: "jellyfin", Target: "/config/x", Content: "x", Requires: "tpu"}}
	m.Services[0].Data = []DataPath{{Target: "/config"}}
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "requires") {
		t.Fatalf("seed requires tpu = %v", err)
	}
}

func TestPlanGPUWiringAndSeed(t *testing.T) {
	none := jellyfinGPUPlan(t, accel.Acceleration{Kind: accel.None, Note: accel.NVIDIAToolkitNote})
	if len(none.GPUs) != 0 || strings.Contains(none.Compose.ComposeYAML, "devices:") {
		t.Fatalf("none plan = %+v", none.GPUs)
	}
	if _, ok := seedFor(none, "encoding.xml"); ok {
		t.Fatal("encoding.xml seeded without a GPU")
	}
	if _, ok := seedFor(none, "network.xml"); !ok {
		t.Fatal("network.xml seed must stay")
	}
	if !strings.Contains(strings.Join(none.Notes, "\n"), "nvidia-ctk runtime configure --runtime=docker") {
		t.Fatalf("notes = %v", none.Notes)
	}

	vaapi := jellyfinGPUPlan(t, accel.Acceleration{Kind: accel.VAAPI,
		Devices: []string{"/dev/dri/renderD128"}, GIDs: []uint32{44}})
	if len(vaapi.GPUs) != 1 || vaapi.GPUs[0].Service != "jellyfin" || vaapi.GPUs[0].Kind != "vaapi" ||
		vaapi.GPUs[0].Devices[0] != "/dev/dri/renderD128" {
		t.Fatalf("gpus = %+v", vaapi.GPUs)
	}
	if !strings.Contains(vaapi.Compose.ComposeYAML, "/dev/dri/renderD128:/dev/dri/renderD128") ||
		!strings.Contains(vaapi.Compose.ComposeYAML, `- "44"`) {
		t.Fatalf("compose:\n%s", vaapi.Compose.ComposeYAML)
	}
	seed, ok := seedFor(vaapi, "encoding.xml")
	if !ok || seed.Source != "/mnt/data/jellyfin/config/config/encoding.xml" ||
		!strings.Contains(seed.Content, "<HardwareAccelerationType>vaapi</HardwareAccelerationType>") ||
		!strings.Contains(seed.Content, "<VaapiDevice>/dev/dri/renderD128</VaapiDevice>") ||
		!strings.Contains(seed.Content, "<EnableHardwareEncoding>true</EnableHardwareEncoding>") ||
		!strings.Contains(seed.Content, "<string>hevc</string>") || strings.Contains(seed.Content, "{{") {
		t.Fatalf("seed = %+v", seed)
	}

	nvidia := jellyfinGPUPlan(t, accel.Acceleration{Kind: accel.NVENC, Devices: []string{"/dev/nvidia0"}})
	seed, ok = seedFor(nvidia, "encoding.xml")
	if !ok || !strings.Contains(seed.Content, "<HardwareAccelerationType>nvenc</HardwareAccelerationType>") ||
		strings.Contains(seed.Content, "VaapiDevice") {
		t.Fatalf("nvenc seed = %+v", seed)
	}
	if !strings.Contains(nvidia.Compose.ComposeYAML, "driver: nvidia") {
		t.Fatalf("compose:\n%s", nvidia.Compose.ComposeYAML)
	}
}

func TestPlanGPUOnlyForDeclaringServices(t *testing.T) {
	req := installRequest() // validManifest declares no gpu
	req.Host.Accel = accel.Acceleration{Kind: accel.NVENC, Devices: []string{"/dev/nvidia0"}, Note: "gpu-note-marker"}
	plan, err := PlanInstall(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.GPUs) != 0 || strings.Contains(plan.Compose.ComposeYAML, "nvidia") ||
		strings.Contains(strings.Join(plan.Notes, "\n"), "gpu-note-marker") {
		t.Fatalf("undeclared service planned a GPU: %+v", plan.GPUs)
	}
}

// S513: the owner's GPU switch across usable, unusable, and no-gpu-service.
func TestPlanGPUChoice(t *testing.T) {
	nvenc := accel.Acceleration{Kind: accel.NVENC, Devices: []string{"/dev/nvidia0"}}
	none := accel.Acceleration{Kind: accel.None, Note: accel.NVIDIAToolkitNote}
	plan := func(choice string, acc accel.Acceleration, name string) (InstallPlan, error) {
		manifest, err := repoCatalog(t).Get(name)
		if err != nil {
			t.Fatal(err)
		}
		host := installHost()
		host.Accel = acc
		return PlanInstall(InstallRequest{Manifest: manifest, Host: host, Domain: "lan", GPU: choice,
			ContainerPorts: map[string]int{name: 8096},
			Storage:        map[storage.Class]string{storage.ClassApplication: "/mnt/data", storage.ClassBulk: "/mnt/bulk"}})
	}
	for _, choice := range []string{"", "auto", "on"} {
		p, err := plan(choice, nvenc, "jellyfin")
		if err != nil || p.GPU == nil || !p.GPU.Granted || p.GPU.Available != "nvenc" || len(p.GPUs) != 1 {
			t.Fatalf("%q usable: %+v %v", choice, p.GPU, err)
		}
		if want := choice; want == "" {
			want = "auto"
		} else if p.GPU.Choice != want {
			t.Fatalf("choice = %q", p.GPU.Choice)
		}
	}
	p, err := plan("off", nvenc, "jellyfin")
	if err != nil || p.GPU == nil || p.GPU.Granted || p.GPU.Choice != "off" || p.GPU.Available != "nvenc" ||
		len(p.GPUs) != 0 || strings.Contains(p.Compose.ComposeYAML, "nvidia") ||
		!strings.Contains(p.GPU.Note, "GPU available (nvenc), turned off by owner") {
		t.Fatalf("off: %+v %v", p.GPU, err)
	}
	if _, ok := seedFor(p, "encoding.xml"); ok {
		t.Fatal("off still seeds encoding.xml")
	}
	p, err = plan("auto", none, "jellyfin")
	if err != nil || p.GPU == nil || p.GPU.Granted || p.GPU.Available != "none" ||
		!strings.Contains(p.GPU.Note, "nvidia-container-toolkit") {
		t.Fatalf("auto unusable: %+v %v", p.GPU, err)
	}
	if _, err = plan("on", none, "jellyfin"); err == nil ||
		!strings.Contains(err.Error(), "no usable GPU stack") || !strings.Contains(err.Error(), "nvidia-container-toolkit") {
		t.Fatalf("on unusable: %v", err)
	}
	if _, err = plan("maybe", nvenc, "jellyfin"); err == nil {
		t.Fatal("invalid choice planned")
	}
	// A package without a gpu service reports nothing; on refuses it.
	req := installRequest()
	req.Host.Accel = nvenc
	if p, err := PlanInstall(req); err != nil || p.GPU != nil || len(p.GPUs) != 0 {
		t.Fatalf("no gpu service: %+v %v", p.GPU, err)
	}
	req.GPU = "on"
	if _, err := PlanInstall(req); err == nil || !strings.Contains(err.Error(), "cannot use a GPU") {
		t.Fatalf("on without gpu service: %v", err)
	}
	req.GPU = "off"
	if p, err := PlanInstall(req); err != nil || p.GPU != nil {
		t.Fatalf("off without gpu service: %+v %v", p.GPU, err)
	}
}
