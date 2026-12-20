package catalog

import (
	"fmt"
	"regexp"
	"strings"
)

// DatabaseKind selects the export mechanics: file copies for
// embedded SQLite, dumps for server databases. Credentials ride
// secret-backed variables at export time (S266: PasswordSecret) — declarations
// name what to export and as whom, never passwords.
type DatabaseKind string

const (
	// DatabaseSQLite exports an embedded database file.
	DatabaseSQLite DatabaseKind = "sqlite"
	// DatabasePostgres dumps a server database with pg_dump.
	DatabasePostgres DatabaseKind = "postgres"
	// DatabaseMariaDB dumps a server database with mariadb-dump.
	DatabaseMariaDB DatabaseKind = "mariadb"
	// DatabaseMySQL dumps a server database with mysqldump.
	DatabaseMySQL DatabaseKind = "mysql"
)

// Valid reports a known database kind.
func (k DatabaseKind) Valid() bool {
	return k == DatabaseSQLite || k.Server()
}

// Server reports a database reached over the network and dumped with
// the engine's own client tools rather than copied as a file.
func (k DatabaseKind) Server() bool {
	return k == DatabasePostgres || k == DatabaseMariaDB || k == DatabaseMySQL
}

var validDBIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// DatabaseBackup declares one database export: the owning service,
// the engine, and the engine parameters. SQLite takes a relative
// contained path to the file; server engines (Postgres, MariaDB,
// MySQL) take database and username with nothing else — cross-engine
// fields refuse rather than silently ignoring what an author
// mistyped.
type DatabaseBackup struct {
	Service  string
	Kind     DatabaseKind
	Path     string
	Database string
	Username string
	// PasswordSecret names the manifest secret (SecretDecl.Name)
	// holding a server database password; backups resolve it from the
	// secret store (S266). Empty means the caller supplies one.
	PasswordSecret string
	// MajorUpgrade says how an update that moves this database to another
	// major version proceeds (ADR-070): dumprestore (the default for
	// postgres, mariadb and mysql) or refuse, for databases whose data an
	// engine dump cannot carry (Immich's vector extensions).
	MajorUpgrade MajorUpgradeMode
}

// MajorUpgradeMode selects what an update does when the database's major
// version changes.
type MajorUpgradeMode string

const (
	// MajorUpgradeDumpRestore dumps, starts the new major on an empty data
	// directory and restores the dump (the default for server engines).
	MajorUpgradeDumpRestore MajorUpgradeMode = "dumprestore"
	// MajorUpgradeRefuse keeps S559's refusal for this database.
	MajorUpgradeRefuse MajorUpgradeMode = "refuse"
)

// SupportsMajorUpgrade reports whether updates may move this database to
// another major version by dump and restore.
func (d DatabaseBackup) SupportsMajorUpgrade() bool {
	if !d.Kind.Server() {
		return false
	}
	return d.MajorUpgrade == "" || d.MajorUpgrade == MajorUpgradeDumpRestore
}

// Validate checks the declaration against known services.
func (d DatabaseBackup) Validate(services map[string]bool) error {
	if !services[d.Service] {
		return fmt.Errorf("catalog: database service %q unknown", d.Service)
	}
	if !d.Kind.Valid() {
		return fmt.Errorf("catalog: database kind must be sqlite, postgres, mariadb or mysql")
	}
	if d.MajorUpgrade != "" && d.MajorUpgrade != MajorUpgradeDumpRestore && d.MajorUpgrade != MajorUpgradeRefuse {
		return fmt.Errorf("catalog: database majorupgrade must be dumprestore or refuse")
	}
	if d.Kind == DatabaseSQLite {
		if d.MajorUpgrade != "" {
			return fmt.Errorf("catalog: sqlite takes no majorupgrade")
		}
		if d.Path == "" || d.Path[0] == '/' || d.Path == "." ||
			strings.HasPrefix(d.Path, "../") || strings.Contains(d.Path, "/../") {
			return fmt.Errorf("catalog: sqlite path must be relative and contained")
		}
		if d.Database != "" || d.Username != "" {
			return fmt.Errorf("catalog: sqlite takes no database or username")
		}
		return nil
	}
	if !validDBIdentifier.MatchString(d.Database) {
		return fmt.Errorf("catalog: %s database must be a valid identifier", d.Kind)
	}
	if !validDBIdentifier.MatchString(d.Username) {
		return fmt.Errorf("catalog: %s username must be a valid identifier", d.Kind)
	}
	if d.Path != "" {
		return fmt.Errorf("catalog: %s takes no path", d.Kind)
	}
	return nil
}

// HookStage orders consistency hooks around data capture.
type HookStage string

const (
	// HookPre runs before capture (quiesce, flush, checkpoint).
	HookPre HookStage = "pre"
	// HookPost runs after capture (resume, verify, notify).
	HookPost HookStage = "post"
)

// BackupHook declares one consistency command executed in a service
// container around capture, in list order within its stage. Timeouts
// bound hook runs (0 means the five-minute default); commands run
// exactly as declared with no shell, so pipelines and redirections
// belong in entrypoints, not here.
type BackupHook struct {
	Stage   HookStage
	Service string
	Command []string
	Timeout int
}

// Validate checks the hook against known services.
func (h BackupHook) Validate(services map[string]bool) error {
	if h.Stage != HookPre && h.Stage != HookPost {
		return fmt.Errorf("catalog: hook stage must be pre or post")
	}
	if !services[h.Service] {
		return fmt.Errorf("catalog: hook service %q unknown", h.Service)
	}
	if len(h.Command) == 0 {
		return fmt.Errorf("catalog: hook command must not be empty")
	}
	for _, arg := range h.Command {
		if arg == "" {
			return fmt.Errorf("catalog: hook arguments must not be empty")
		}
	}
	if h.Timeout != 0 && (h.Timeout < 5 || h.Timeout > 3600) {
		return fmt.Errorf("catalog: hook timeout must be 0 or 5-3600 seconds")
	}
	return nil
}
