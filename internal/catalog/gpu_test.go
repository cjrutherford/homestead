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
	first := gen(accel.Acceleration{Kind: accel.VAAPI, Devices: []string{"/dev/dri/renderD128"}})
	second := gen(accel.Acceleration{Kind: accel.VAAPI, Devices: []string{"/dev/dri/renderD128"}})
	if first != second {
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
	m.Services[0].GPU = "tpu"
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "gpu") {
		t.Fatalf("gpu tpu = %v", err)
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

func immichGPUPlan(t *testing.T, acc accel.Acceleration, choice string) InstallPlan {
	t.Helper()
	manifest, err := repoCatalog(t).Get("immich")
	if err != nil {
		t.Fatal(err)
	}
	host := installHost()
	host.Accel = acc
	plan, err := PlanInstall(InstallRequest{Manifest: manifest, Host: host, Domain: "lan", GPU: choice,
		ContainerPorts: map[string]int{"server": 2283},
		Storage:        map[storage.Class]string{storage.ClassApplication: "/mnt/data", storage.ClassBulk: "/mnt/bulk"}})
	if err != nil {
		t.Fatalf("PlanInstall: %v", err)
	}
	return plan
}

// serviceBlock returns one service's rendered compose block.
func serviceBlock(t *testing.T, compose, name string) string {
	t.Helper()
	start := strings.Index(compose, "\n  "+name+":\n")
	if start < 0 {
		t.Fatalf("no service %s in:\n%s", name, compose)
	}
	rest := compose[start+1:]
	for i := 1; i+3 < len(rest); i++ {
		if rest[i] == '\n' && rest[i+1] == ' ' && rest[i+2] == ' ' && rest[i+3] != ' ' {
			return rest[:i]
		}
	}
	return rest
}

func TestImmichGoldenNVIDIA(t *testing.T) {
	plan := immichGPUPlan(t, accel.Acceleration{Kind: accel.NVENC, Devices: []string{"/dev/nvidia0"}}, "")
	ml := serviceBlock(t, plan.Compose.ComposeYAML, "machine-learning")
	if !strings.Contains(ml, "image: "+curatedImmichImage(t, "ghcr.io/immich-app/immich-machine-learning:v3.3.0-cuda")+"\n") ||
		!strings.Contains(ml, "driver: nvidia") || strings.Contains(ml, "group_add") {
		t.Fatalf("ml:\n%s", ml)
	}
	server := serviceBlock(t, plan.Compose.ComposeYAML, "server")
	if !strings.Contains(server, "image: "+curatedImmichImage(t, "ghcr.io/immich-app/immich-server:v3.3.0")+"\n") || !strings.Contains(server, "driver: nvidia") {
		t.Fatalf("server:\n%s", server)
	}
	if db := serviceBlock(t, plan.Compose.ComposeYAML, "database"); strings.Contains(db, "nvidia") {
		t.Fatalf("database got a GPU:\n%s", db)
	}
	var found bool
	for _, gpu := range plan.GPUs {
		if gpu.Service == "machine-learning" {
			found = gpu.Use == GPUCompute && gpu.Image == curatedImmichImage(t, "ghcr.io/immich-app/immich-machine-learning:v3.3.0-cuda")
		}
	}
	if !found || len(plan.GPUs) != 2 {
		t.Fatalf("gpus = %+v", plan.GPUs)
	}
}

func TestImmichGoldenAMD(t *testing.T) {
	plan := immichGPUPlan(t, accel.Acceleration{Kind: accel.VAAPI,
		Devices: []string{"/dev/dri/renderD128"}, GIDs: []uint32{44}, KFD: "/dev/kfd", KFDGID: 992}, "")
	ml := serviceBlock(t, plan.Compose.ComposeYAML, "machine-learning")
	wantML := `    devices:
      - /dev/dri/renderD128:/dev/dri/renderD128
      - /dev/kfd:/dev/kfd
    group_add:
      - "44"
      - "992"
`
	if !strings.Contains(ml, "image: "+curatedImmichImage(t, "ghcr.io/immich-app/immich-machine-learning:v3.3.0-rocm")+"\n") || !strings.Contains(ml, wantML) {
		t.Fatalf("ml:\n%s", ml)
	}
	// VAAPI for server: render nodes only, no /dev/kfd, base image.
	server := serviceBlock(t, plan.Compose.ComposeYAML, "server")
	wantServer := `    devices:
      - /dev/dri/renderD128:/dev/dri/renderD128
    group_add:
      - "44"
`
	if !strings.Contains(server, wantServer) || strings.Contains(server, "kfd") ||
		!strings.Contains(server, "image: "+curatedImmichImage(t, "ghcr.io/immich-app/immich-server:v3.3.0")+"\n") {
		t.Fatalf("server:\n%s", server)
	}
}

func TestImmichIntelUsesRenderNodesAndOpenVINO(t *testing.T) {
	plan := immichGPUPlan(t, accel.Acceleration{Kind: accel.QSV, Devices: []string{"/dev/dri/renderD128"}, GIDs: []uint32{44}}, "")
	ml := serviceBlock(t, plan.Compose.ComposeYAML, "machine-learning")
	if !strings.Contains(ml, "v3.3.0-openvino@sha256:") || strings.Contains(ml, "kfd") || !strings.Contains(ml, "/dev/dri/renderD128") {
		t.Fatalf("ml:\n%s", ml)
	}
}

func TestImmichGPUOffKeepsCPUImage(t *testing.T) {
	plan := immichGPUPlan(t, accel.Acceleration{Kind: accel.NVENC, Devices: []string{"/dev/nvidia0"}}, GPUOff)
	if len(plan.GPUs) != 0 || strings.Contains(plan.Compose.ComposeYAML, "-cuda") || strings.Contains(plan.Compose.ComposeYAML, "nvidia") {
		t.Fatalf("off plan:\n%s", plan.Compose.ComposeYAML)
	}
}

func TestComputeMissingVendorKeepsBaseImageWithNote(t *testing.T) {
	m := validManifest()
	m.Services[0].Image = "example/ml:1.0.0" + testDigest
	m.Services[0].GPU = GPUCompute
	m.Services[0].GPUImages = map[string]string{VendorNVIDIA: "example/ml:1.0.0-cuda" + testDigest}
	req := installRequest()
	req.Manifest = m
	req.Host.Accel = accel.Acceleration{Kind: accel.VAAPI, Devices: []string{"/dev/dri/renderD128"}, GIDs: []uint32{44}}
	plan, err := PlanInstall(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.GPUs) != 0 || strings.Contains(plan.Compose.ComposeYAML, "/dev/dri") || strings.Contains(plan.Compose.ComposeYAML, "-cuda") ||
		!strings.Contains(strings.Join(plan.Notes, "\n"), "keeps its CPU image") {
		t.Fatalf("plan = %+v notes = %v\n%s", plan.GPUs, plan.Notes, plan.Compose.ComposeYAML)
	}
}

func TestGPUImagesValidation(t *testing.T) {
	base := func() Manifest {
		m := validManifest()
		m.Services[0].Image = "example/ml:1.0.0" + testDigest
		m.Services[0].GPU = GPUCompute
		m.Services[0].GPUImages = map[string]string{VendorNVIDIA: "example/ml:1.0.0-cuda" + testDigest}
		return m
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("valid: %v", err)
	}
	cases := map[string]func(*Manifest){
		"needs gpu: compute": func(m *Manifest) { m.Services[0].GPU = GPUVideo },
		"is unknown": func(m *Manifest) {
			m.Services[0].GPUImages = map[string]string{"apple": "example/ml:1.0.0-x" + testDigest}
		},
		"must be example/ml":      func(m *Manifest) { m.Services[0].GPUImages[VendorNVIDIA] = "example/other:1.0.0-cuda" + testDigest },
		"tag starting \"1.0.0-\"": func(m *Manifest) { m.Services[0].GPUImages[VendorNVIDIA] = "example/ml:1.1.0-cuda" + testDigest },
	}
	for want, mutate := range cases {
		m := base()
		mutate(&m)
		if err := m.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: err = %v", want, err)
		}
	}
}

func TestGPUVariantOf(t *testing.T) {
	svc := Service{Image: "ghcr.io/x/ml:v2@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", GPU: GPUCompute, GPUImages: map[string]string{
		VendorNVIDIA: "ghcr.io/x/ml:v2-cuda" + testDigest, VendorAMD: "ghcr.io/x/ml:v2-rocm" + testDigest}}
	for running, want := range map[string]string{
		"ghcr.io/x/ml:v1-cuda": VendorNVIDIA, "ghcr.io/x/ml:v2-rocm": VendorAMD, "ghcr.io/x/ml:v1": "", "ghcr.io/x/other:v1-cuda": "",
	} {
		got, ok := svc.GPUVariantOf(running)
		if got != want || ok != (want != "") {
			t.Fatalf("%s = %q %v", running, got, ok)
		}
	}
}

// testDigest pins a fixture image the way the catalog does (ADR-068).
const testDigest = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// curatedImmichImage returns the pinned form of an Immich image as the
// curated manifest writes it, so golden checks follow digest refreshes.
func curatedImmichImage(t *testing.T, unpinnedRef string) string {
	t.Helper()
	m, err := loadCurated(t).Get("immich")
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, svc := range m.Services {
		all = append(all, svc.Image)
		for _, v := range svc.GPUImages {
			all = append(all, v)
		}
	}
	for _, image := range all {
		if unpinned(image) == unpinnedRef {
			return image
		}
	}
	t.Fatalf("immich names no image %s", unpinnedRef)
	return ""
}
