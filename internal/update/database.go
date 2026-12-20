package update

import (
	"path"
	"strings"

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
