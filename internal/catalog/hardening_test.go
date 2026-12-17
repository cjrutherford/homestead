package catalog

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func renderedSecurityOpts(t *testing.T, yamlText string) map[string][]string {
	t.Helper()
	var doc struct {
		Services map[string]struct {
			SecurityOpt []string `yaml:"security_opt"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(yamlText), &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for name, svc := range doc.Services {
		out[name] = svc.SecurityOpt
	}
	return out
}

func TestMergeSecurityOpt(t *testing.T) {
	cases := []struct {
		name     string
		existing []string
		on       bool
		want     string
	}{
		{"adds to none", nil, true, "no-new-privileges:true"},
		{"merges", []string{"seccomp=unconfined"}, true, "seccomp=unconfined,no-new-privileges:true"},
		{"keeps existing option once", []string{"no-new-privileges:true"}, true, "no-new-privileges:true"},
		{"opt-out removes", []string{"seccomp=unconfined", "no-new-privileges:true"}, false, "seccomp=unconfined"},
		{"opt-out of none", nil, false, ""},
	}
	for _, c := range cases {
		if got := strings.Join(mergeSecurityOpt(c.existing, c.on), ","); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestGenerateNoNewPrivilegesDefaultAndOptOut(t *testing.T) {
	m := validManifest()
	m.Services = append(m.Services, Service{Name: "db", Image: "postgres:16.4@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"})
	files, err := Generate(m, Generation{})
	if err != nil {
		t.Fatal(err)
	}
	for name, opts := range renderedSecurityOpts(t, files.ComposeYAML) {
		if len(opts) != 1 || opts[0] != NoNewPrivilegesOpt {
			t.Errorf("service %s security_opt = %v", name, opts)
		}
	}
	off := false
	m.Services[0].Hardening = &Hardening{NoNewPrivileges: &off, Reason: "entrypoint runs sudo to chown the media directory"}
	files, err = Generate(m, Generation{})
	if err != nil {
		t.Fatal(err)
	}
	got := renderedSecurityOpts(t, files.ComposeYAML)
	if len(got["jellyfin"]) != 0 || len(got["db"]) != 1 {
		t.Fatalf("opt-out render = %v", got)
	}
}

func TestHardeningOptOutNeedsReason(t *testing.T) {
	off, on := false, true
	m := validManifest()
	m.Services[0].Hardening = &Hardening{NoNewPrivileges: &off}
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "reason") {
		t.Fatalf("opt-out without reason = %v", err)
	}
	m.Services[0].Hardening = &Hardening{NoNewPrivileges: &off, Reason: "the image's entrypoint calls sudo"}
	if err := m.Validate(); err != nil {
		t.Fatalf("opt-out with reason: %v", err)
	}
	m.Services[0].Hardening = &Hardening{NoNewPrivileges: &on, Reason: "not needed"}
	if err := m.Validate(); err == nil {
		t.Fatal("a reason on a kept default must be refused")
	}
}

// Every curated app renders no-new-privileges on every service unless its
// manifest opts out (S551, G-7).
func TestCuratedCatalogNoNewPrivileges(t *testing.T) {
	catalog := repoCatalog(t)
	for _, name := range catalog.Names() {
		manifest, err := catalog.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(name, func(t *testing.T) {
			files, err := Generate(manifest, Generation{})
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			got := renderedSecurityOpts(t, files.ComposeYAML)
			if len(got) != len(manifest.Services) {
				t.Fatalf("rendered %d services, manifest has %d", len(got), len(manifest.Services))
			}
			for _, svc := range manifest.Services {
				has := false
				for _, opt := range got[svc.Name] {
					has = has || opt == NoNewPrivilegesOpt
				}
				if has != svc.NoNewPrivilegesOn() {
					t.Errorf("service %s: no-new-privileges rendered=%v, manifest wants %v", svc.Name, has, svc.NoNewPrivilegesOn())
				}
			}
		})
	}
}

func renderedCaps(t *testing.T, yamlText string) (drop, add map[string][]string) {
	t.Helper()
	var doc struct {
		Services map[string]struct {
			CapDrop []string `yaml:"cap_drop"`
			CapAdd  []string `yaml:"cap_add"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(yamlText), &doc); err != nil {
		t.Fatal(err)
	}
	drop, add = map[string][]string{}, map[string][]string{}
	for name, svc := range doc.Services {
		drop[name], add[name] = svc.CapDrop, svc.CapAdd
	}
	return drop, add
}

func TestGenerateCapDropDefaultAndOptOut(t *testing.T) {
	m := validManifest()
	m.Services = append(m.Services, Service{Name: "db", Image: "postgres:16.4@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"})
	m.Services[0].Hardening = &Hardening{Capabilities: []string{"CHOWN", "SETUID"}}
	files, err := Generate(m, Generation{})
	if err != nil {
		t.Fatal(err)
	}
	drop, add := renderedCaps(t, files.ComposeYAML)
	if strings.Join(drop["jellyfin"], ",") != "ALL" || strings.Join(add["jellyfin"], ",") != "CHOWN,SETUID" {
		t.Fatalf("jellyfin drop=%v add=%v", drop["jellyfin"], add["jellyfin"])
	}
	if strings.Join(drop["db"], ",") != "ALL" || len(add["db"]) != 0 {
		t.Fatalf("db drop=%v add=%v", drop["db"], add["db"])
	}
	off := false
	m.Services[0].Hardening = &Hardening{DropCapabilities: &off, Reason: "the image needs every default capability to start"}
	files, err = Generate(m, Generation{})
	if err != nil {
		t.Fatal(err)
	}
	drop, add = renderedCaps(t, files.ComposeYAML)
	if len(drop["jellyfin"]) != 0 || len(add["jellyfin"]) != 0 || len(drop["db"]) != 1 {
		t.Fatalf("opt-out drop=%v add=%v", drop, add)
	}
}

func TestMergeCapAdd(t *testing.T) {
	got := strings.Join(mergeCapAdd([]string{"NET_RAW", "CHOWN"}, []string{"CHOWN", "SETUID"}), ",")
	if got != "NET_RAW,CHOWN,SETUID" {
		t.Fatalf("got %q", got)
	}
}

func TestHardeningCapabilityValidation(t *testing.T) {
	off := false
	cases := []struct {
		name string
		h    Hardening
		want string
	}{
		{"unknown", Hardening{Capabilities: []string{"CAP_CHOWN"}}, "not a Linux capability"},
		{"lowercase", Hardening{Capabilities: []string{"chown"}}, "not a Linux capability"},
		{"dangerous no reason", Hardening{Capabilities: []string{"NET_ADMIN"}}, "reason"},
		{"dangerous SYS_PTRACE no reason", Hardening{Capabilities: []string{"SYS_PTRACE"}}, "reason"},
		{"opt-out no reason", Hardening{DropCapabilities: &off}, "reason"},
		{"opt-out with list", Hardening{DropCapabilities: &off, Capabilities: []string{"CHOWN"}, Reason: "the image needs every default capability"}, "cannot be listed"},
		{"stray reason", Hardening{Capabilities: []string{"CHOWN"}, Reason: "not needed for anything at all"}, "belongs only"},
	}
	for _, c := range cases {
		m := validManifest()
		h := c.h
		m.Services[0].Hardening = &h
		if err := m.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	m := validManifest()
	m.Services[0].Hardening = &Hardening{Capabilities: []string{"NET_ADMIN", "CHOWN"}, Reason: "the service builds a network namespace at start"}
	if err := m.Validate(); err != nil {
		t.Fatalf("dangerous capability with reason: %v", err)
	}
}

// Every curated service renders cap_drop ALL and exactly its manifest
// add-back list unless it opts out (S557, G-7).
func TestCuratedCatalogCapDrop(t *testing.T) {
	catalog := repoCatalog(t)
	for _, name := range catalog.Names() {
		manifest, err := catalog.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(name, func(t *testing.T) {
			files, err := Generate(manifest, Generation{})
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			drop, add := renderedCaps(t, files.ComposeYAML)
			for _, svc := range manifest.Services {
				if !svc.DropCapabilitiesOn() {
					if len(drop[svc.Name]) != 0 || len(add[svc.Name]) != 0 {
						t.Errorf("service %s opts out but renders drop=%v add=%v", svc.Name, drop[svc.Name], add[svc.Name])
					}
					continue
				}
				if strings.Join(drop[svc.Name], ",") != "ALL" {
					t.Errorf("service %s cap_drop = %v, want [ALL]", svc.Name, drop[svc.Name])
				}
				if strings.Join(add[svc.Name], ",") != strings.Join(svc.AddedCapabilities(), ",") {
					t.Errorf("service %s cap_add = %v, manifest wants %v", svc.Name, add[svc.Name], svc.AddedCapabilities())
				}
			}
		})
	}
}
