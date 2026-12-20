package update

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"homestead/internal/store"
)

// RetainedKeep is how long the old data directory of a database major
// upgrade is kept before the daemon removes it (S563, ADR-070).
const RetainedKeep = 14 * 24 * time.Hour

// Retained is one old data directory kept after a database major upgrade.
type Retained struct {
	ID        int64
	Package   string
	Service   string
	Engine    string
	OldMajor  int
	NewMajor  int
	DataDir   string // the service's current data directory
	Path      string // the retained directory
	SizeBytes int64  // 0 when unknown
	CreatedAt time.Time
	ExpiresAt time.Time
}

// RecordRetained stores a retained directory with its expiry.
func RecordRetained(st *store.Store, r Retained) error {
	_, err := st.DB().Exec(`INSERT INTO retained_database_data
	(package, service, engine, old_major, new_major, data_dir, path, size_bytes, created_at, expires_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Package, r.Service, r.Engine, r.OldMajor, r.NewMajor, r.DataDir, r.Path, r.SizeBytes,
		r.CreatedAt.UTC().Format(time.RFC3339), r.ExpiresAt.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("update: record retained data %s: %w", r.Path, err)
	}
	return nil
}

// ListRetained returns the retained directories not yet removed, oldest
// expiry first.
func ListRetained(st *store.Store) ([]Retained, error) {
	rows, err := st.DB().Query(`SELECT id, package, service, engine, old_major, new_major, data_dir, path,
	size_bytes, created_at, expires_at FROM retained_database_data WHERE removed_at IS NULL ORDER BY expires_at, id`)
	if err != nil {
		return nil, fmt.Errorf("update: list retained data: %w", err)
	}
	defer rows.Close()
	var out []Retained
	for rows.Next() {
		var r Retained
		var created, expires string
		if err := rows.Scan(&r.ID, &r.Package, &r.Service, &r.Engine, &r.OldMajor, &r.NewMajor, &r.DataDir, &r.Path,
			&r.SizeBytes, &created, &expires); err != nil {
			return nil, fmt.Errorf("update: list retained data: %w", err)
		}
		r.CreatedAt, _ = time.Parse(time.RFC3339, created)
		r.ExpiresAt, _ = time.Parse(time.RFC3339, expires)
		out = append(out, r)
	}
	return out, rows.Err()
}

func markRetainedRemoved(db *sql.DB, id int64, at time.Time) error {
	_, err := db.Exec(`UPDATE retained_database_data SET removed_at = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), id)
	return err
}

// ExpiredAuditAction audits each removal and each refusal.
const (
	AuditRetainedRemoved = "update.database.retained.removed"
	AuditRetainedRefused = "update.database.retained.refused"
)

// ExpireRetained removes every retained directory whose time has come.
// A path is removed only when it is recorded, a real directory (never a
// symlink), named like a retained directory of its own data directory,
// and a sibling of that data directory but not the data directory itself.
// A missing path marks the row gone; a refused one stays recorded and is
// audited each run. It returns the number removed.
func ExpireRetained(st *store.Store, now time.Time, audit func(action string, ok bool, detail string)) (int, error) {
	rows, err := ListRetained(st)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, r := range rows {
		if r.ExpiresAt.After(now) {
			continue
		}
		label := fmt.Sprintf("%s/%s %s %d", r.Package, r.Service, r.Engine, r.OldMajor)
		info, err := os.Lstat(r.Path)
		if os.IsNotExist(err) {
			if err := markRetainedRemoved(st.DB(), r.ID, now); err != nil {
				return removed, err
			}
			audit(AuditRetainedRemoved, true, fmt.Sprintf("%s: %s was already gone", label, r.Path))
			continue
		}
		if reason := retainedRefusal(r, info, err); reason != "" {
			audit(AuditRetainedRefused, false, fmt.Sprintf("%s: %s not removed: %s", label, r.Path, reason))
			continue
		}
		if err := os.RemoveAll(r.Path); err != nil {
			audit(AuditRetainedRemoved, false, fmt.Sprintf("%s: remove %s: %v", label, r.Path, err))
			continue
		}
		if err := markRetainedRemoved(st.DB(), r.ID, now); err != nil {
			return removed, err
		}
		removed++
		audit(AuditRetainedRemoved, true, fmt.Sprintf("%s: removed %s after %s", label, r.Path, RetainedKeep))
	}
	return removed, nil
}

// retainedRefusal returns why a recorded path must not be removed, or "".
func retainedRefusal(r Retained, info os.FileInfo, statErr error) string {
	switch {
	case statErr != nil:
		return "cannot inspect it: " + statErr.Error()
	case info.Mode()&os.ModeSymlink != 0:
		return "it is a symbolic link"
	case !info.IsDir():
		return "it is not a directory"
	case !filepath.IsAbs(r.Path) || !filepath.IsAbs(r.DataDir) || filepath.Clean(r.Path) != r.Path:
		return "its path is not an absolute clean path"
	case r.Path == filepath.Clean(r.DataDir):
		return "it is the service's current data directory"
	case filepath.Dir(r.Path) != filepath.Dir(r.DataDir):
		return "it is not next to the service's data directory"
	}
	pattern := regexp.MustCompile(`^` + regexp.QuoteMeta(filepath.Base(r.DataDir)) + `\.` + regexp.QuoteMeta(r.Engine) + `\d+-\d{12}$`)
	if !pattern.MatchString(filepath.Base(r.Path)) {
		return "its name does not match a retained data directory"
	}
	return ""
}
