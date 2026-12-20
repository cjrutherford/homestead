package update

import (
	"strings"
	"testing"

	"homestead/internal/catalog"
)

// majorManifest pins the manifest at the running major so only the registry
// can offer a newer one.
func majorManifest(mut func(*catalog.Manifest)) catalog.Manifest {
	return dbManifest(func(m *catalog.Manifest) {
		m.Services[2].Image = pin(pgOld)
		if mut != nil {
			mut(m)
		}
	})
}

func majorDiscoveries(tags ...string) map[string]Discovery {
	return map[string]Discovery{"postgresql": {Service: "postgresql", Registry: RegistryUnknown, Tags: tags}}
}

var pgTags = []string{"16.4-alpine", "16-alpine", "17-alpine", "17.2-alpine", "18-alpine", "18.0-alpine",
	"18rc1-alpine", "18.1-beta1-alpine", "19-alpine3.21", "17.2", "17.2-bookworm", "latest"}

func TestDefaultPlanListsDatabaseMajorOffer(t *testing.T) {
	plan, err := PlanUpdateWith(majorManifest(nil), dbRunning(pgOld), majorDiscoveries(pgTags...), &fakeResolver{}, PlanOptions{})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.DatabaseUpgrades) != 0 || plan.DatabaseMajor {
		t.Fatalf("default plan must stay in-major: %+v", plan)
	}
	if len(plan.DatabaseMajorsAvailable) != 1 {
		t.Fatalf("offers = %+v", plan.DatabaseMajorsAvailable)
	}
	offer := plan.DatabaseMajorsAvailable[0]
	if offer.Service != "postgresql" || offer.Current != "16-alpine" || offer.Offered != "18.0-alpine" {
		t.Fatalf("offer = %+v", offer)
	}
	// In-major moves still happen: 16.4-alpine is newer than 16-alpine.
	for _, s := range plan.Services {
		if s.Service == "postgresql" && !strings.Contains(s.Target, "16.4-alpine") {
			t.Fatalf("in-major target = %s", s.Target)
		}
	}
}

func TestOptInPlansDatabaseUpgrade(t *testing.T) {
	plan, err := PlanUpdateWith(majorManifest(nil), dbRunning(pgOld), majorDiscoveries(pgTags...), &fakeResolver{}, PlanOptions{DatabaseMajor: true})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if !plan.DatabaseMajor || len(plan.DatabaseUpgrades) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	up := plan.DatabaseUpgrades[0]
	if up.FromMajor != 16 || up.ToMajor != 18 || !plan.Backup || len(plan.DatabaseMajorsAvailable) != 0 {
		t.Fatalf("upgrade = %+v plan = %+v", up, plan)
	}
	for _, s := range plan.Services {
		if s.Service == "postgresql" && !strings.Contains(s.Target, ":18.0-alpine@") {
			t.Fatalf("target = %s, want newest stable -alpine major (never rc, beta, bookworm or alpine3.21)", s.Target)
		}
	}
}

func TestOptInHoldsUnsupportedDatabase(t *testing.T) {
	m := majorManifest(func(m *catalog.Manifest) { m.Database.MajorUpgrade = catalog.MajorUpgradeRefuse })
	plan, err := PlanUpdateWith(m, dbRunning(pgOld), majorDiscoveries(pgTags...), &fakeResolver{}, PlanOptions{DatabaseMajor: true})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.DatabaseUpgrades) != 0 || len(plan.DatabaseMajorsAvailable) != 0 {
		t.Fatalf("unsupported service must stay in-major: %+v", plan)
	}
	held := false
	for _, w := range plan.Warnings {
		held = held || (strings.Contains(w, "stays on its running major") && strings.Contains(w, "postgresql"))
	}
	if !held {
		t.Fatalf("warnings = %v", plan.Warnings)
	}
	for _, s := range plan.Services {
		if s.Service == "postgresql" && strings.Contains(s.Target, ":18") {
			t.Fatalf("moved to %s", s.Target)
		}
	}
	// Without the opt-in the held service is silent and offers nothing.
	plan, _ = PlanUpdateWith(m, dbRunning(pgOld), majorDiscoveries(pgTags...), &fakeResolver{}, PlanOptions{})
	if len(plan.DatabaseMajorsAvailable) != 0 || len(plan.Warnings) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestOfferKeepsVariantAndSkipsPrereleases(t *testing.T) {
	cases := []struct {
		name    string
		running string
		tags    []string
		want    string
	}{
		{"alpine stays alpine", "16-alpine", []string{"17", "17-bookworm", "17-alpine", "18-alpine3.21"}, "17-alpine"},
		{"plain stays plain", "16", []string{"17-alpine", "17.1", "18rc1", "18.0-beta2"}, "17.1"},
		{"prereleases only", "16-alpine", []string{"17rc1-alpine", "17.0-rc2-alpine", "17-beta1-alpine", "18-devel-alpine"}, ""},
		{"no newer major", "16-alpine", []string{"16.9-alpine", "15-alpine"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := newestOtherMajor(tc.running, tc.tags); got != tc.want {
				t.Fatalf("newestOtherMajor = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNewerTagsSkipsPrereleaseVariants(t *testing.T) {
	got := NewerTags("16-alpine", []string{"17rc1-alpine", "17-alpine", "17-bookworm", "17.0-beta1-alpine"})
	if len(got) != 1 || got[0] != "17-alpine" {
		t.Fatalf("NewerTags = %v", got)
	}
}

func TestOptInChangesReviewedTargets(t *testing.T) {
	plain, _ := PlanUpdateWith(majorManifest(nil), dbRunning(pgOld), majorDiscoveries(pgTags...), &fakeResolver{}, PlanOptions{})
	opted, _ := PlanUpdateWith(majorManifest(nil), dbRunning(pgOld), majorDiscoveries(pgTags...), &fakeResolver{}, PlanOptions{DatabaseMajor: true})
	target := func(p UpdatePlan) string {
		for _, s := range p.Services {
			if s.Service == "postgresql" {
				return s.Target
			}
		}
		return ""
	}
	if target(plain) == "" || target(plain) == target(opted) {
		t.Fatalf("targets must differ: %q vs %q", target(plain), target(opted))
	}
}
