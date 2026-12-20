package update

import (
	"fmt"
	"sort"

	"homestead/internal/catalog"
	"homestead/internal/imageref"
)

// ServiceUpdate is one service's version move: current running image,
// target image, and where the target came from. Targets prefer the
// newest registry listing, falling back to manifest pins when
// registries stay silent — curated intent outranks silence, never
// staleness.
type ServiceUpdate struct {
	Service string
	Current string
	Target  string
	Source  string
	// Digest is the sha256 digest Target is pinned to (ADR-068); the plan
	// preview shows it and apply uses exactly this reference.
	Digest string
}

// UpdatePlan is the reviewable change set for one package: per-service
// moves, whether backups must run first with the reason, affected
// services to restart, and warnings worth reading before approving —
// notably major version jumps, which routinely carry migrations.
type UpdatePlan struct {
	Package   string
	Services  []ServiceUpdate
	Backup    bool
	BackupWhy string
	Affected  []string
	Warnings  []string
	// Provenance records, per service, which registry discovery asked
	// and whether it answered (S343). It explains a service that shows
	// no registry update instead of letting silence read as current.
	Provenance []ServiceProvenance
	// DatabaseUpgrades lists the database services that move to another
	// major version by dump and restore (ADR-070). Apply runs them as
	// visible steps with rollback; a plan with entries forces Backup.
	DatabaseUpgrades []DatabaseUpgrade
	// DatabaseMajor records that the owner opted this plan into registry
	// database majors (ADR-070, S562). The plan's pinned targets differ
	// from the default plan's, so the reviewed targets bind the choice.
	DatabaseMajor bool
	// DatabaseMajorsAvailable lists supported database services whose
	// registry offers a newer major than the plan moves to. Without the
	// opt-in they are information only; with it they are already in the plan.
	DatabaseMajorsAvailable []DatabaseMajorOffer
}

// PlanOptions are the owner's explicit choices for one plan.
type PlanOptions struct {
	// DatabaseMajor lets engine-supported database services move to a newer
	// major found in the registry (S562). Off, the plan stays in-major.
	DatabaseMajor bool
}

// DatabaseMajorOffer is a registry database major the owner may opt into:
// the running tag and the newest stable tag of the same variant on a newer
// major.
type DatabaseMajorOffer struct {
	Service string
	Current string
	Offered string
}

// ServiceProvenance is one service's registry story: the registry and
// repository discovery asked, whether it answered, and why not when it
// did not. A locally built image has no registry and says so.
type ServiceProvenance struct {
	Service    string
	Registry   string
	Repository string
	Discovered bool
	Local      bool
	Reason     string
}

// PlanUpdate produces the update plan from a manifest, running image
// tags by service, and registry-newer tags by service: registry
// maxima win where present, manifest pins cover the rest, and
// services already current stay out. Backup flags whenever the
// manifest declares database exports or backup paths; affected lists
// updated services. Empty moves plan cleanly — nothing to do reads as
// nothing, never as failure.
//
// resolver turns each proposed registry tag into a digest at plan time
// (ADR-068); a tag that cannot be resolved refuses the plan.
func PlanUpdate(manifest catalog.Manifest, running map[string]string, registry map[string][]string, resolver DigestResolver) (UpdatePlan, error) {
	discoveries := map[string]Discovery{}
	for service, tags := range registry {
		discoveries[service] = Discovery{Service: service, Registry: RegistryUnknown, Tags: tags}
	}
	return PlanUpdateFromDiscoveries(manifest, running, discoveries, resolver)
}

// PlanUpdateFromDiscoveries is PlanUpdate over full registry results: the
// same plan, plus per-service provenance recording which registry
// answered. Callers that only hold tags keep using PlanUpdate.
func PlanUpdateFromDiscoveries(manifest catalog.Manifest, running map[string]string, discoveries map[string]Discovery, resolver DigestResolver) (UpdatePlan, error) {
	return PlanUpdateWith(manifest, running, discoveries, resolver, PlanOptions{})
}

// PlanUpdateWith is PlanUpdateFromDiscoveries with the owner's plan options.
func PlanUpdateWith(manifest catalog.Manifest, running map[string]string, discoveries map[string]Discovery, resolver DigestResolver, opts PlanOptions) (UpdatePlan, error) {
	registry := map[string][]string{}
	for service, discovery := range discoveries {
		if discovery.Err == nil {
			registry[service] = discovery.Tags
		}
	}
	plan, err := planUpdate(manifest, running, registry, resolver, opts)
	if err != nil {
		return UpdatePlan{}, err
	}
	plan.Provenance = provenanceOf(manifest, discoveries)
	return plan, nil
}

// provenanceOf lists discovery provenance sorted by service, matching
// the plan's move order, and names the reason a registry gave nothing.
func provenanceOf(manifest catalog.Manifest, discoveries map[string]Discovery) []ServiceProvenance {
	var out []ServiceProvenance
	for _, service := range manifest.Services {
		discovery, ok := discoveries[service.Name]
		if !ok {
			continue
		}
		entry := ServiceProvenance{
			Service:    service.Name,
			Registry:   discovery.Registry,
			Repository: discovery.Repository,
			Local:      discovery.Local,
			Discovered: discovery.Err == nil && !discovery.Local,
		}
		switch {
		case discovery.Local:
			entry.Reason = "locally built image"
		case discovery.Err != nil:
			entry.Reason = discovery.Err.Error()
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Service < out[j].Service })
	return out
}

func planUpdate(manifest catalog.Manifest, running map[string]string, registry map[string][]string, resolver DigestResolver, opts PlanOptions) (UpdatePlan, error) {
	if err := manifest.Validate(); err != nil {
		return UpdatePlan{}, err
	}
	images := map[string]string{}
	for _, service := range manifest.Services {
		images[service.Name] = service.Image
	}
	plan := UpdatePlan{Package: manifest.Name, DatabaseMajor: opts.DatabaseMajor}
	for _, service := range manifest.Services {
		current, ok := running[service.Name]
		if !ok {
			continue
		}
		target := images[service.Name]
		// A service running a GPU image variant (S514) moves to the new
		// release's variant of the same vendor, never to the base image.
		if vendor, ok := service.GPUVariantOf(current); ok {
			target = service.GPUImages[vendor]
		}
		source := SourceManifest
		isDatabase := IsDatabaseService(manifest, service)
		tags := registry[service.Name]
		var otherMajor string
		if isDatabase {
			all := tags
			tags = sameMajorTags(tagOf(current), all)
			otherMajor = newestOtherMajor(tagOf(current), all)
			if otherMajor != "" && opts.DatabaseMajor {
				if _, supported := planDatabaseUpgrade(manifest, service, current, current); supported {
					tags = append(tags, stableSameVariant(tagOf(current), all)...)
				}
			}
		}
		if newer := NewerTags(tagOf(target), tags); len(newer) > 0 {
			pinned, err := pinNewTag(resolver, target, newer[0])
			if err != nil {
				return UpdatePlan{}, &RefusedError{Reason: fmt.Sprintf("%s: %v", service.Name, err)}
			}
			target = pinned
			source = SourceRegistry
		}
		if otherMajor != "" {
			plan.noteDatabaseMajor(manifest, service, current, target, otherMajor, opts)
		}
		if current == target {
			continue
		}
		upgrade := false
		if isDatabase && databaseMajorChanges(current, target) {
			entry, ok := planDatabaseUpgrade(manifest, service, current, target)
			if !ok {
				return UpdatePlan{}, &RefusedError{Reason: fmt.Sprintf(
					"%s: database major upgrade refused (%s -> %s); a database major upgrade needs a dump/restore or pg_upgrade path that Homestead does not do yet, and the new major cannot read the old data directory",
					service.Name, tagOf(current), tagOf(target))}
			}
			entry.Dependents = otherServices(manifest, service.Name)
			plan.DatabaseUpgrades = append(plan.DatabaseUpgrades, entry)
			plan.Warnings = append(plan.Warnings, entry.Warning())
			if source == SourceRegistry {
				// A registry major is not a catalog-tested pairing (ADR-070):
				// the app itself may not support the new database yet.
				plan.Warnings = append(plan.Warnings, fmt.Sprintf(
					"%s %s comes from the registry, not a Homestead release: check that %s supports it before applying",
					service.Name, tagOf(target), manifest.Title))
			}
			upgrade = true
		}
		plan.Services = append(plan.Services, ServiceUpdate{
			Service: service.Name, Current: current, Target: target, Source: source,
			Digest: digestOf(target),
		})
		if !upgrade && majorBump(current, target) {
			plan.Warnings = append(plan.Warnings,
				fmt.Sprintf("%s jumps major versions (%s -> %s); expect migrations",
					service.Name, tagOf(current), tagOf(target)))
		}
	}
	sort.Slice(plan.Services, func(i, j int) bool { return plan.Services[i].Service < plan.Services[j].Service })
	if manifest.Database != nil || len(manifest.BackupPaths) > 0 {
		plan.Backup = true
		plan.BackupWhy = backupReason(manifest)
	}
	if len(plan.DatabaseUpgrades) > 0 {
		plan.Backup = true
		plan.BackupWhy = "database major upgrade needs a verified backup first"
	}
	for _, update := range plan.Services {
		plan.Affected = append(plan.Affected, update.Service)
	}
	return plan, nil
}

// tagOf extracts the tag from an image reference, digest or not.
func tagOf(image string) string {
	ref, err := imageref.Parse(image)
	if err != nil {
		return ""
	}
	return ref.Tag
}

// digestOf extracts the digest an image reference is pinned to.
func digestOf(image string) string {
	ref, err := imageref.Parse(image)
	if err != nil {
		return ""
	}
	return ref.Digest
}

// pinNewTag moves an image reference to a newer registry tag and pins it
// to that tag's digest, resolved now (ADR-068). With no resolver, or when
// the registry cannot say, the plan is refused: there is no fallback to a
// bare tag.
func pinNewTag(resolver DigestResolver, image, tag string) (string, error) {
	ref, err := imageref.Parse(image)
	if err != nil {
		return "", err
	}
	next := ref.WithTag(tag)
	if resolver == nil {
		return "", fmt.Errorf("update: no registry digest resolver; refusing to plan %s unpinned", next)
	}
	digest, err := resolver.ResolveDigest(next.String())
	if err != nil {
		return "", fmt.Errorf("update plan refused: cannot resolve a digest for %s: %w", next, err)
	}
	if !imageref.ValidDigest(digest) {
		return "", fmt.Errorf("update plan refused: resolver returned a malformed digest %q for %s", digest, next)
	}
	return next.WithDigest(digest).String(), nil
}

// RefusedError marks an update plan refused because a proposed tag could
// not be pinned to a digest (ADR-068). It is the registry's answer, not a
// broken manifest, so listings can show it per package.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return e.Reason }

// majorBump reports major version changes between image tags: the
// first numeric component differing with an upgrade on the left.
// Unparseable tags never claim majorness — unknown means cautious,
// not alarming.
func majorBump(current, target string) bool {
	currentTag := tagOf(current)
	targetTag := tagOf(target)
	currentNumbers, _, ok := splitTag(currentTag)
	if !ok || len(currentNumbers) == 0 {
		return false
	}
	targetNumbers, _, ok := splitTag(targetTag)
	if !ok || len(targetNumbers) == 0 {
		return false
	}
	if currentNumbers[0] == targetNumbers[0] {
		return false
	}
	for i := 0; i < len(currentNumbers) && i < len(targetNumbers); i++ {
		if targetNumbers[i] != currentNumbers[i] {
			return targetNumbers[i] > currentNumbers[i]
		}
	}
	return len(targetNumbers) > len(currentNumbers)
}

// backupReason names why backups precede an update: database exports
// first (consistency matters most), then declared paths.
func backupReason(manifest catalog.Manifest) string {
	if manifest.Database != nil {
		return "database exports declared"
	}
	return "backup paths declared"
}

// noteDatabaseMajor records what the registry's newer database major means
// for the plan: an offer the owner can opt into, or (with the opt-in on an
// unsupported service) a warning that the service stays in-major.
func (p *UpdatePlan) noteDatabaseMajor(manifest catalog.Manifest, service catalog.Service, current, target, offered string, opts PlanOptions) {
	if !newerThan(offered, tagOf(target)) {
		return
	}
	if _, supported := planDatabaseUpgrade(manifest, service, current, current); !supported {
		if opts.DatabaseMajor {
			p.Warnings = append(p.Warnings, fmt.Sprintf(
				"%s: registry offers %s, but Homestead cannot upgrade this database by dump and restore; it stays on its running major",
				service.Name, offered))
		}
		return
	}
	p.DatabaseMajorsAvailable = append(p.DatabaseMajorsAvailable, DatabaseMajorOffer{
		Service: service.Name, Current: tagOf(current), Offered: offered,
	})
}
