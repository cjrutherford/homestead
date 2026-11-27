// Package accel detects which GPU stack the host can offer a container
// for hardware video work (ADR-064, formerly internal/jellyfin).
//
// Detection is host-side and conservative: a stack is usable only when
// both halves exist, so a half-present stack falls through to the next
// one rather than planning mappings the kernel or Docker cannot serve.
// ARM SoC paths (rkmpp and friends) stay out; they need per-board
// validation no slice owns yet.
package accel

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
)

// Kind selects the transcode path: vendor stacks where detected,
// software fallback otherwise.
type Kind string

const (
	// None transcodes on CPU: always available, never fastest.
	None Kind = "none"
	// VAAPI drives AMD GPUs through render nodes.
	VAAPI Kind = "vaapi"
	// QSV drives Intel Quick Sync through render nodes.
	QSV Kind = "qsv"
	// NVENC drives NVIDIA GPUs through the NVIDIA container runtime.
	NVENC Kind = "nvenc"
)

// NVIDIAToolkitNote is the plan note for NVIDIA device nodes without a
// registered Docker runtime.
const NVIDIAToolkitNote = "an NVIDIA GPU was found, but Docker has no nvidia runtime: install nvidia-container-toolkit and run `nvidia-ctk runtime configure --runtime=docker` (then restart Docker) to let apps use it"

// Acceleration is the detected configuration. Devices are host device
// paths: render nodes for VAAPI/QSV (passed through), nvidia nodes for
// NVENC (informational; the NVIDIA runtime injects them). GIDs are the
// numeric host groups owning the render nodes. Note explains a stack
// that was present but unusable.
type Acceleration struct {
	Kind    Kind
	Devices []string
	GIDs    []uint32
	Note    string
	// KFD is /dev/kfd on an AMD host that has it, with KFDGID the owning
	// group (S514): ROCm compute needs it beside the render nodes. Video
	// services never receive it.
	KFD    string
	KFDGID uint32
}

// Roots are the filesystem and runtime sources detection reads, kept as
// parameters so tests use fake trees.
type Roots struct {
	Sys string
	Dev string
	// Runtimes lists the runtime names Docker reports; nil reads as none.
	Runtimes func() []string
	// Owner returns the numeric GID owning a device node.
	Owner func(path string) (uint32, bool)
}

var (
	renderNode = regexp.MustCompile(`^renderD[0-9]+$`)
	nvidiaNode = regexp.MustCompile(`^nvidia`)
)

// Detect inspects the live host. runtimes lists Docker's runtime names.
func Detect(runtimes func() []string) Acceleration {
	return DetectRoots(Roots{Sys: "/sys", Dev: "/dev", Runtimes: runtimes, Owner: statGID})
}

func statGID(path string) (uint32, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return stat.Gid, true
}

// pciVendor normalizes sysfs vendor IDs ("0x8086") for comparison.
func pciVendor(id string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(id)), "0x")
}

// DetectRoots maps the host to the transcode path, preferring NVIDIA,
// then Intel Quick Sync, then AMD VAAPI.
func DetectRoots(roots Roots) Acceleration {
	result := Acceleration{Kind: None}
	if nodes := globNames(roots.Dev, nvidiaNode); len(nodes) > 0 {
		if hasRuntime(roots, "nvidia") {
			return Acceleration{Kind: NVENC, Devices: nodes}
		}
		result.Note = NVIDIAToolkitNote
	}
	byVendor := map[string][]string{}
	for _, name := range globNames(filepath.Join(roots.Dev, "dri"), renderNode) {
		raw, err := os.ReadFile(filepath.Join(roots.Sys, "class", "drm", filepath.Base(name), "device", "vendor"))
		if err != nil {
			continue
		}
		vendor := pciVendor(string(raw))
		byVendor[vendor] = append(byVendor[vendor], name)
	}
	for _, candidate := range []struct {
		vendor string
		kind   Kind
	}{{"8086", QSV}, {"1002", VAAPI}} {
		nodes := byVendor[candidate.vendor]
		if len(nodes) == 0 {
			continue
		}
		result.Kind = candidate.kind
		result.Devices = nodes
		seen := map[uint32]bool{}
		for _, node := range nodes {
			if gid, ok := roots.Owner(node); ok && !seen[gid] {
				seen[gid] = true
				result.GIDs = append(result.GIDs, gid)
			}
		}
		sort.Slice(result.GIDs, func(i, j int) bool { return result.GIDs[i] < result.GIDs[j] })
		if candidate.kind == VAAPI {
			kfd := filepath.Join(roots.Dev, "kfd")
			if _, err := os.Stat(kfd); err == nil {
				if gid, ok := roots.Owner(kfd); ok {
					result.KFD, result.KFDGID = kfd, gid
				}
			}
		}
		break
	}
	return result
}

func hasRuntime(roots Roots, name string) bool {
	if roots.Runtimes == nil {
		return false
	}
	for _, runtime := range roots.Runtimes() {
		if runtime == name {
			return true
		}
	}
	return false
}

// globNames returns the sorted full paths of dir entries matching re.
func globNames(dir string, re *regexp.Regexp) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		if re.MatchString(entry.Name()) {
			out = append(out, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(out)
	return out
}
