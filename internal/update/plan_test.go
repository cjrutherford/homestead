package update

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"homestead/internal/catalog"
	"homestead/internal/exposure"
)

// fakeDigest is a stable stand-in digest for an image reference.
func fakeDigest(image string) string {
	sum := sha256.Sum256([]byte(image))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// pin renders an image the way the catalog writes it: tag plus digest.
func pin(image string) string { return image + "@" + fakeDigest(image) }

// fakeResolver resolves any tag to its fakeDigest, with no network, and
// fails for images listed in fail.
type fakeResolver struct {
	fail  map[string]error
	asked []string
}

func (f *fakeResolver) ResolveDigest(image string) (string, error) {
	f.asked = append(f.asked, image)
	if err := f.fail[image]; err != nil {
		return "", err
	}
	return fakeDigest(image), nil
}

func planManifest() catalog.Manifest {
	return catalog.Manifest{
		Name: "photos", Version: "1.0.0", Title: "Photos", Blurb: "Photos.",
		Description: "Photos.", Category: "media", Icon: "mdi:image",
		Services: []catalog.Service{
			{Name: "web", Image: pin("example/web:2.1.0")},
			{Name: "worker", Image: pin("example/worker:1.0.0")},
		},
		Requirements: catalog.Requirements{MemoryMB: 64},
		Exposure: exposure.PackageExposure{Package: "photos", Endpoints: []exposure.EndpointExposure{
			{Endpoint: "web", Recommended: "local"},
		}},
		BackupPaths: []string{"config"},
	}
}

func TestPlanUpdate(t *testing.T) {
	running := map[string]string{
		"web":    "example/web:1.9.0",
		"worker": pin("example/worker:1.0.0"),
	}
	registry := map[string][]string{
		"web": {"2.2.0", "2.1.0"},
	}
	plan, err := PlanUpdate(planManifest(), running, registry, &fakeResolver{})
	if err != nil {
		t.Fatalf("PlanUpdate: %v", err)
	}
	if len(plan.Services) != 1 {
		t.Fatalf("services = %+v", plan.Services)
	}
	move := plan.Services[0]
	if move.Service != "web" || move.Current != "example/web:1.9.0" ||
		move.Target != pin("example/web:2.2.0") || move.Digest != fakeDigest("example/web:2.2.0") || move.Source != SourceRegistry {
		t.Fatalf("move = %+v", move)
	}
	if !plan.Backup || !strings.Contains(plan.BackupWhy, "backup paths") {
		t.Fatalf("backup = %v %q", plan.Backup, plan.BackupWhy)
	}
	if len(plan.Affected) != 1 || plan.Affected[0] != "web" {
		t.Fatalf("affected = %v", plan.Affected)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "1.9.0 -> 2.2.0") {
		t.Fatalf("warnings = %v", plan.Warnings)
	}
}

func TestPlanUpdateManifestPin(t *testing.T) {
	// Silent registries fall back to manifest pins.
	plan, err := PlanUpdate(planManifest(),
		map[string]string{"web": "example/web:1.0.0", "worker": pin("example/worker:1.0.0")}, nil, nil)
	if err != nil {
		t.Fatalf("PlanUpdate: %v", err)
	}
	if len(plan.Services) != 1 || plan.Services[0].Target != pin("example/web:2.1.0") ||
		plan.Services[0].Source != SourceManifest {
		t.Fatalf("services = %+v", plan.Services)
	}
	// Current everything plans cleanly empty.
	plan, err = PlanUpdate(planManifest(),
		map[string]string{"web": pin("example/web:2.1.0"), "worker": pin("example/worker:1.0.0")}, nil, nil)
	if err != nil {
		t.Fatalf("PlanUpdate: %v", err)
	}
	if len(plan.Services) != 0 || len(plan.Affected) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	if !plan.Backup {
		t.Fatal("backup flag dropped on empty plan")
	}
}

func TestPlanUpdateMajorWarning(t *testing.T) {
	manifest := planManifest()
	manifest.Database = &catalog.DatabaseBackup{Service: "worker", Kind: catalog.DatabaseSQLite, Path: "db.sqlite"}
	plan, err := PlanUpdate(manifest,
		map[string]string{"web": "example/web:1.9.0", "worker": pin("example/worker:1.0.0")}, nil, nil)
	if err != nil {
		t.Fatalf("PlanUpdate: %v", err)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "major versions") ||
		!strings.Contains(plan.Warnings[0], "1.9.0 -> 2.1.0") {
		t.Fatalf("warnings = %v", plan.Warnings)
	}
	if !strings.Contains(plan.BackupWhy, "database") {
		t.Fatalf("backup why = %q", plan.BackupWhy)
	}
	if _, err := PlanUpdate(catalog.Manifest{}, nil, nil, nil); err == nil {
		t.Fatal("planned invalid manifest")
	}
}

// S514: a service running a GPU image variant updates to the new
// release's variant, not the base image and not a stale variant.
func TestPlanUpdateKeepsGPUVariant(t *testing.T) {
	manifest := planManifest()
	manifest.Services[0].Image = pin("example/web:2.1.0")
	manifest.Services[0].GPU = catalog.GPUCompute
	manifest.Services[0].GPUImages = map[string]string{
		catalog.VendorNVIDIA: pin("example/web:2.1.0-cuda"),
		catalog.VendorAMD:    pin("example/web:2.1.0-rocm"),
	}
	running := func(image string) map[string]string {
		return map[string]string{"web": image, "worker": pin("example/worker:1.0.0")}
	}
	for current, want := range map[string]string{
		"example/web:1.0.0-cuda": pin("example/web:2.1.0-cuda"),
		"example/web:1.0.0-rocm": pin("example/web:2.1.0-rocm"),
		"example/web:1.0.0":      pin("example/web:2.1.0"),
	} {
		plan, err := PlanUpdate(manifest, running(current), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Services) != 1 || plan.Services[0].Target != want {
			t.Fatalf("%s -> %+v, want %s", current, plan.Services, want)
		}
	}
	// A current variant plans nothing.
	plan, err := PlanUpdate(manifest, running(pin("example/web:2.1.0-cuda")), nil, nil)
	if err != nil || len(plan.Services) != 0 {
		t.Fatalf("current variant = %+v %v", plan.Services, err)
	}
	// A newer registry release stays in the variant family.
	plan, err = PlanUpdate(manifest, running(pin("example/web:2.1.0-cuda")),
		map[string][]string{"web": {"2.2.0", "2.2.0-cuda", "2.2.0-rocm"}}, &fakeResolver{})
	if err != nil || len(plan.Services) != 1 || plan.Services[0].Target != pin("example/web:2.2.0-cuda") {
		t.Fatalf("registry = %+v %v", plan.Services, err)
	}
}

// ADR-068: a tag the registry offers is pinned by the digest resolved at
// plan time, and the plan carries that exact reference.
func TestPlanUpdateResolvesDigest(t *testing.T) {
	resolver := &fakeResolver{}
	plan, err := PlanUpdate(planManifest(),
		map[string]string{"web": pin("example/web:2.1.0"), "worker": pin("example/worker:1.0.0")},
		map[string][]string{"web": {"2.2.0"}}, resolver)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolver.asked) != 1 || resolver.asked[0] != "example/web:2.2.0" {
		t.Fatalf("resolver asked %v", resolver.asked)
	}
	move := plan.Services[0]
	if move.Target != "example/web:2.2.0@"+fakeDigest("example/web:2.2.0") || move.Digest != fakeDigest("example/web:2.2.0") {
		t.Fatalf("move = %+v", move)
	}
}

func TestPlanUpdateRefusesWhenDigestCannotBeResolved(t *testing.T) {
	running := map[string]string{"web": pin("example/web:2.1.0"), "worker": pin("example/worker:1.0.0")}
	registry := map[string][]string{"web": {"2.2.0"}}
	failing := &fakeResolver{fail: map[string]error{"example/web:2.2.0": errors.New("registry status 503")}}
	_, err := PlanUpdate(planManifest(), running, registry, failing)
	var refused *RefusedError
	if !errors.As(err, &refused) || !strings.Contains(err.Error(), "cannot resolve a digest") || !strings.Contains(err.Error(), "503") {
		t.Fatalf("err = %v", err)
	}
	// No resolver at all never falls back to the bare tag.
	if _, err := PlanUpdate(planManifest(), running, registry, nil); !errors.As(err, &refused) {
		t.Fatalf("nil resolver err = %v", err)
	}
	// A malformed digest from a resolver is refused too.
	bad := badResolver{}
	if _, err := PlanUpdate(planManifest(), running, registry, bad); !errors.As(err, &refused) {
		t.Fatalf("bad digest err = %v", err)
	}
}

type badResolver struct{}

func (badResolver) ResolveDigest(string) (string, error) { return "sha256:short", nil }
