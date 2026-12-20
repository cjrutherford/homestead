package update

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
	"homestead/internal/catalog"
	"homestead/internal/imageref"
)

// databaseRepos are image repository names (last path segment) that are
// database servers regardless of what the manifest declares.
var databaseRepos = map[string]bool{
	"postgres": true, "mariadb": true, "mysql": true, "mongo": true,
}

// IsDatabaseService reports whether a service holds a database server's
// data, so an update must never move it across a major version (ADR-069).
// A service is a database service when it is the manifest's server
// database backup target (an embedded SQLite file is migrated by the app
// itself and does not count), when it mounts a data path marked
// database: true, or when its image repository is postgres, mariadb,
// mysql or mongo, or any repository whose name contains "postgres"
// (pgvecto-rs and pgvector style images).
func IsDatabaseService(manifest catalog.Manifest, service catalog.Service) bool {
	if manifest.Database != nil && manifest.Database.Service == service.Name &&
		manifest.Database.Kind != catalog.DatabaseSQLite {
		return true
	}
	for _, data := range service.Data {
		if data.Database && !data.Ephemeral {
			return true
		}
	}
	ref, err := imageref.Parse(service.Image)
	if err != nil {
		return false
	}
	name := strings.ToLower(path.Base(ref.Repository))
	return databaseRepos[name] || strings.Contains(name, "postgres")
}

// majorOf returns the first numeric component of an image tag.
func majorOf(tag string) (int, bool) {
	numbers, _, ok := splitTag(tag)
	if !ok || len(numbers) == 0 {
		return 0, false
	}
	return numbers[0], true
}

// sameMajorTags keeps the registry tags whose major matches the current
// tag's. With no parseable current major it keeps none: the service holds
// at its manifest target.
func sameMajorTags(currentTag string, tags []string) []string {
	major, ok := majorOf(currentTag)
	if !ok {
		return nil
	}
	var out []string
	for _, tag := range tags {
		if m, ok := majorOf(tag); ok && m == major {
			out = append(out, tag)
		}
	}
	return out
}

// prereleaseTag matches tags carrying a prerelease marker (rc, beta, alpha,
// devel and the like), including glued forms such as "18rc1".
var prereleaseTag = regexp.MustCompile(`(?i)(^|[^a-z])(rc|beta|alpha|devel|dev|pre|preview|nightly|snapshot)[0-9]*([^a-z]|$)`)

// stableSameVariant keeps the registry tags that have the running tag's
// variant suffix exactly (16-alpine only offers -alpine tags, never a
// non-alpine or -bookworm one) and carry no prerelease marker.
func stableSameVariant(currentTag string, tags []string) []string {
	_, suffix, ok := splitTag(currentTag)
	if !ok {
		return nil
	}
	var out []string
	for _, tag := range tags {
		if _, s, ok := splitTag(tag); ok && s == suffix && !prereleaseTag.MatchString(tag) {
			out = append(out, tag)
		}
	}
	return out
}

// newestOtherMajor is the newest stable same-variant registry tag on a
// major above the running one, or "" when there is none.
func newestOtherMajor(currentTag string, tags []string) string {
	major, ok := majorOf(currentTag)
	if !ok {
		return ""
	}
	var higher []string
	for _, tag := range stableSameVariant(currentTag, tags) {
		if m, ok := majorOf(tag); ok && m > major {
			higher = append(higher, tag)
		}
	}
	// NewerTags orders newest first; comparing against a floor below every
	// candidate keeps them all.
	if newest := NewerTags(fmt.Sprintf("%d%s", major, variantOf(currentTag)), higher); len(newest) > 0 {
		return newest[0]
	}
	return ""
}

func variantOf(tag string) string {
	_, suffix, _ := splitTag(tag)
	return suffix
}

// databaseMajorChanges reports a move between two parseable, different
// majors in either direction. Unparseable tags are not claimed to differ.
func databaseMajorChanges(current, target string) bool {
	from, ok := majorOf(tagOf(current))
	if !ok {
		return false
	}
	to, ok := majorOf(tagOf(target))
	return ok && from != to
}

// DatabaseUpgrade is one database service that moves to another major
// version by dump and restore (ADR-070). The planner fills what the
// manifest and tags say; ResolveDatabaseData adds the host data directory
// and its size once the stack is known.
type DatabaseUpgrade struct {
	Service   string
	Engine    string
	FromMajor int
	ToMajor   int
	// DataTarget is the container path of the database data mount and
	// DataDir its host directory ("" until resolved).
	DataTarget string
	DataDir    string
	// DataBytes is the data directory's size and NeededBytes the free space
	// the upgrade wants on its filesystem: a restored copy plus the dump.
	DataBytes   int64
	NeededBytes int64
	// Dependents are the other services of the stack; they are stopped
	// before the dump so no write is lost between dump and cut-over.
	Dependents []string
}

// Warning is the one-line statement of what the upgrade does.
func (u DatabaseUpgrade) Warning() string {
	return fmt.Sprintf("%s: %s major upgrade %d -> %d by dump and restore: back up, stop the other services, dump the database, move the old data directory aside (kept 14 days), start %s %d on an empty directory, restore the dump, then verify the whole stack; any failure puts the old data and images back",
		u.Service, u.Engine, u.FromMajor, u.ToMajor, u.Engine, u.ToMajor)
}

// planDatabaseUpgrade reports whether a database major move can run by
// dump and restore: the service is the manifest's server database block
// service, the block does not opt out, and the service has a persistent
// data mount marked as database data.
func planDatabaseUpgrade(manifest catalog.Manifest, service catalog.Service, current, target string) (DatabaseUpgrade, bool) {
	db := manifest.Database
	if db == nil || db.Service != service.Name || !db.SupportsMajorUpgrade() {
		return DatabaseUpgrade{}, false
	}
	from, ok := majorOf(tagOf(current))
	if !ok {
		return DatabaseUpgrade{}, false
	}
	to, ok := majorOf(tagOf(target))
	if !ok {
		return DatabaseUpgrade{}, false
	}
	for _, data := range service.Data {
		if data.Database && !data.Ephemeral {
			return DatabaseUpgrade{
				Service: service.Name, Engine: string(db.Kind),
				FromMajor: from, ToMajor: to, DataTarget: data.Target,
			}, true
		}
	}
	return DatabaseUpgrade{}, false
}

func otherServices(manifest catalog.Manifest, service string) []string {
	var out []string
	for _, svc := range manifest.Services {
		if svc.Name != service {
			out = append(out, svc.Name)
		}
	}
	sort.Strings(out)
	return out
}

// upgradeHeadroom is the free space kept beyond the restored copy and the
// dump, for the fresh cluster's own files and WAL.
const upgradeHeadroom = 64 << 20

// treeSize sums regular file sizes under dir; a seam for tests.
var treeSize = func(dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	return total, err
}

// ResolveDatabaseData fills each database upgrade's host data directory
// (the bind source of its data target in the stack's compose.yaml) and its
// size. A stack that is missing leaves the entries unresolved; apply then
// refuses with the reason.
func (p *UpdatePlan) ResolveDatabaseData(stackDir string) {
	for i := range p.DatabaseUpgrades {
		up := &p.DatabaseUpgrades[i]
		dir, err := composeBindSource(stackDir, up.Service, up.DataTarget)
		if err != nil {
			continue
		}
		up.DataDir = dir
		if size, err := treeSize(dir); err == nil {
			up.DataBytes = size
			up.NeededBytes = 2*size + upgradeHeadroom
		}
	}
}

// composeBindSource finds the host source of a service's bind mount at a
// container path in the stack's compose.yaml.
func composeBindSource(stackDir, service, target string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(stackDir, composeYAMLName))
	if err != nil {
		return "", err
	}
	var doc struct {
		Services map[string]struct {
			Volumes []struct {
				Type   string `yaml:"type"`
				Source string `yaml:"source"`
				Target string `yaml:"target"`
			} `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return "", err
	}
	for _, volume := range doc.Services[service].Volumes {
		if volume.Type == "bind" && volume.Target == target && filepath.IsAbs(volume.Source) {
			return filepath.Clean(volume.Source), nil
		}
	}
	return "", fmt.Errorf("update: %s has no bind mount at %s", service, target)
}
