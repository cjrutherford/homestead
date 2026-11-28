package accel

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type fake struct {
	t    *testing.T
	root string
}

func (f fake) node(rel string) {
	path := filepath.Join(f.root, "dev", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fake) vendor(render, id string) {
	dir := filepath.Join(f.root, "sys", "class", "drm", render, "device")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "vendor"), []byte(id+"\n"), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fake) roots(runtimes []string, gids map[string]uint32) Roots {
	return Roots{
		Sys: filepath.Join(f.root, "sys"), Dev: filepath.Join(f.root, "dev"),
		Runtimes: func() []string { return runtimes },
		Owner: func(path string) (uint32, bool) {
			gid, ok := gids[filepath.Base(path)]
			return gid, ok
		},
	}
}

func TestDetectNVIDIA(t *testing.T) {
	f := fake{t, t.TempDir()}
	f.node("nvidia0")
	f.node("nvidiactl")
	got := DetectRoots(f.roots([]string{"runc", "nvidia"}, nil))
	if got.Kind != NVENC || len(got.Devices) != 2 || got.Note != "" {
		t.Fatalf("with runtime = %+v", got)
	}
	got = DetectRoots(f.roots([]string{"runc"}, nil))
	if got.Kind != None || got.Note != NVIDIAToolkitNote {
		t.Fatalf("without runtime = %+v", got)
	}
	got = DetectRoots(f.roots(nil, nil))
	if got.Kind != None || got.Note == "" {
		t.Fatalf("no runtimes = %+v", got)
	}
}

func TestDetectRenderNodesFilterByVendorAndCaptureGID(t *testing.T) {
	f := fake{t, t.TempDir()}
	f.node("dri/renderD128")
	f.node("dri/renderD129")
	f.node("dri/card0")
	f.vendor("renderD128", "0x1002")
	f.vendor("renderD129", "0x1002")
	gids := map[string]uint32{"renderD128": 992, "renderD129": 44}
	got := DetectRoots(f.roots(nil, gids))
	want := Acceleration{
		Kind:    VAAPI,
		Devices: []string{filepath.Join(f.root, "dev/dri/renderD128"), filepath.Join(f.root, "dev/dri/renderD129")},
		GIDs:    []uint32{44, 992},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("amd = %+v, want %+v", got, want)
	}
}

func TestDetectIntelBeatsAMDAndFiltersOtherVendors(t *testing.T) {
	f := fake{t, t.TempDir()}
	f.node("dri/renderD128")
	f.node("dri/renderD129")
	f.vendor("renderD128", "0x1002")
	f.vendor("renderD129", "0X8086")
	got := DetectRoots(f.roots(nil, map[string]uint32{"renderD129": 105}))
	if got.Kind != QSV || len(got.Devices) != 1 || filepath.Base(got.Devices[0]) != "renderD129" ||
		!reflect.DeepEqual(got.GIDs, []uint32{105}) {
		t.Fatalf("mixed = %+v", got)
	}
}

func TestDetectNVIDIAWinsOverRenderNodes(t *testing.T) {
	f := fake{t, t.TempDir()}
	f.node("nvidia0")
	f.node("dri/renderD128")
	f.vendor("renderD128", "0x8086")
	if got := DetectRoots(f.roots([]string{"nvidia"}, nil)); got.Kind != NVENC {
		t.Fatalf("mixed = %+v", got)
	}
	// Without the runtime the Intel node still serves.
	got := DetectRoots(f.roots(nil, nil))
	if got.Kind != QSV || got.Note != NVIDIAToolkitNote {
		t.Fatalf("fallthrough = %+v", got)
	}
}

func TestDetectNone(t *testing.T) {
	f := fake{t, t.TempDir()}
	f.node("dri/card0")              // display node alone is never passed
	f.node("dri/renderD128")         // no vendor file: unknown vendor
	f.vendor("renderD130", "0x10de") // other vendor, no node
	if got := DetectRoots(f.roots(nil, nil)); got.Kind != None || len(got.Devices) != 0 || got.Note != "" {
		t.Fatalf("none = %+v", got)
	}
	if got := DetectRoots(Roots{Sys: "/nonexistent", Dev: "/nonexistent"}); got.Kind != None {
		t.Fatalf("missing roots = %+v", got)
	}
}

func TestDetectAMDRecordsKFD(t *testing.T) {
	f := fake{t, t.TempDir()}
	f.node("dri/renderD128")
	f.vendor("renderD128", "0x1002")
	got := DetectRoots(f.roots(nil, map[string]uint32{"renderD128": 44}))
	if got.Kind != VAAPI || got.KFD != "" {
		t.Fatalf("without kfd = %+v", got)
	}
	f.node("kfd")
	got = DetectRoots(f.roots(nil, map[string]uint32{"renderD128": 44, "kfd": 992}))
	if got.KFD != filepath.Join(f.root, "dev", "kfd") || got.KFDGID != 992 || len(got.GIDs) != 1 || got.GIDs[0] != 44 {
		t.Fatalf("with kfd = %+v", got)
	}
	// Intel never records it.
	g := fake{t, t.TempDir()}
	g.node("dri/renderD128")
	g.node("kfd")
	g.vendor("renderD128", "0x8086")
	if got := DetectRoots(g.roots(nil, map[string]uint32{"kfd": 992})); got.KFD != "" {
		t.Fatalf("intel = %+v", got)
	}
}
