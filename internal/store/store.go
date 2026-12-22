// Package store owns Homestead's SQLite operational state (S013; see ADR-003).
//
// The store opens (or creates) the database, enforces connection pragmas,
// and applies ordered, idempotent schema migrations. Domain read/write APIs
// belong to the owning slices — operations (S060+), identity (S020),
// sessions (S032), onboarding wizards (S036+) — which extend the skeleton
// tables below through new migrations; this package provides the versioned
// handle they build on.
//
// The driver is modernc.org/sqlite (pure Go, no cgo) so the daemon stays a
// self-contained static binary per ADR-001.
package store

import (
	"database/sql"
	"fmt"
	"path/filepath"

	"homestead/internal/layout"

	_ "modernc.org/sqlite"
)

// DBFileName is the operational database file inside LibDir.
const DBFileName = "homestead.db"

// CurrentVersion is the latest schema version. Each new migration bumps it.
const CurrentVersion = 70

// DefaultPath returns the production database path. The parent directory is
// provisioned by S012 (layout.Ensure / provision-layout.sh); Open does not
// create parents, so a missing LibDir fails loudly instead of scattering
// state.
func DefaultPath() string {
	return filepath.Join(layout.LibDir.Path, DBFileName)
}

type migration struct {
	version int
	name    string
	sql     string
	// after runs in the migration's transaction once sql has applied, for
	// work SQL cannot do (S554 chains existing audit rows with SHA-256).
	after func(tx *sql.Tx) error
}

var migrations = []migration{
	{
		version: 1,
		name:    "base domain tables",
		sql: `
CREATE TABLE IF NOT EXISTS operations (
	id INTEGER PRIMARY KEY,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS identities (
	id INTEGER PRIMARY KEY,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	id INTEGER PRIMARY KEY,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS onboarding (
	id INTEGER PRIMARY KEY,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S019 secure claim: appliance state singleton plus single-use
		// tokens. Plaintext tokens never touch the database — only
		// SHA-256 hashes. First-administrator records belong to S020.
		version: 2,
		name:    "appliance claim state",
		sql: `
CREATE TABLE IF NOT EXISTS appliance (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	state TEXT NOT NULL DEFAULT 'UNCLAIMED'
);
INSERT INTO appliance (id, state) SELECT 1, 'UNCLAIMED'
	WHERE NOT EXISTS (SELECT 1 FROM appliance WHERE id = 1);
CREATE TABLE IF NOT EXISTS claim_tokens (
	id INTEGER PRIMARY KEY,
	token_hash BLOB NOT NULL UNIQUE,
	expires_at TEXT NOT NULL,
	used_at TEXT,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);`,
	},
	{
		// S020 administrator authentication: first-administrator
		// credentials on identities plus durable session tokens.
		// Enforcement on other endpoints arrives in later slices.
		version: 3,
		name:    "administrator auth",
		sql: `
ALTER TABLE identities ADD COLUMN username TEXT;
ALTER TABLE identities ADD COLUMN password_hash BLOB;
CREATE UNIQUE INDEX IF NOT EXISTS identities_username_unique
	ON identities(username) WHERE username IS NOT NULL;
ALTER TABLE sessions ADD COLUMN identity_id INTEGER REFERENCES identities(id);
ALTER TABLE sessions ADD COLUMN token_hash BLOB;
ALTER TABLE sessions ADD COLUMN expires_at TEXT NOT NULL DEFAULT '';`,
	},
	{
		// S036 resumable wizards: per-wizard step plus opaque JSON payload.
		// Payloads hold UI progress only — never secrets (claim tokens and
		// passwords stay out; see S019/S020).
		version: 4,
		name:    "wizard state",
		sql: `
CREATE TABLE IF NOT EXISTS wizard_state (
	wizard TEXT PRIMARY KEY,
	step TEXT NOT NULL,
	payload TEXT NOT NULL DEFAULT '{}',
	updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);`,
	},
	{
		// S060 operation domain: typed operations with status/result/error
		// plus ordered steps. Execution (S061), events (S062), and audit
		// (S063) build on these records.
		version: 5,
		name:    "operation records",
		sql: `
ALTER TABLE operations ADD COLUMN type TEXT NOT NULL DEFAULT '';
ALTER TABLE operations ADD COLUMN status TEXT NOT NULL DEFAULT 'pending';
ALTER TABLE operations ADD COLUMN payload TEXT NOT NULL DEFAULT '{}';
ALTER TABLE operations ADD COLUMN result TEXT NOT NULL DEFAULT '';
ALTER TABLE operations ADD COLUMN error TEXT NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS operation_steps (
	id INTEGER PRIMARY KEY,
	operation_id INTEGER NOT NULL REFERENCES operations(id),
	position INTEGER NOT NULL,
	name TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'pending',
	started_at TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS operation_steps_operation
	ON operation_steps(operation_id, position);`,
	},
	{
		// S063 audit trail: append-only actor/action/plan/outcome records
		// including owner overrides. No update or delete path exists.
		version: 6,
		name:    "audit trail",
		sql: `
CREATE TABLE IF NOT EXISTS audit_entries (
	id INTEGER PRIMARY KEY,
	actor TEXT NOT NULL,
	action TEXT NOT NULL,
	plan TEXT NOT NULL DEFAULT '',
	outcome TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	override INTEGER NOT NULL DEFAULT 0,
	override_reason TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS audit_entries_actor
	ON audit_entries(actor, id);`,
	},
	{
		// S096 secret store: DNS/API secret values live here encrypted
		// (AES-GCM, key in a root-only file — see internal/secret), never
		// in desired YAML, logs, or API responses. The table holds nonce
		// plus ciphertext only; updates replace rows outright.
		version: 7,
		name:    "secret store",
		sql: `
CREATE TABLE IF NOT EXISTS secrets (
	name TEXT PRIMARY KEY,
	nonce BLOB NOT NULL,
	ciphertext BLOB NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S125 owner overrides: current per-host exposure exceptions
		// with reasons, actors, and management flags. The append-only
		// audit trail (S063) records every grant and revocation; this
		// table holds the live set readers enforce.
		version: 8,
		name:    "exposure overrides",
		sql: `
CREATE TABLE IF NOT EXISTS exposure_overrides (
	host TEXT PRIMARY KEY,
	to_exposure TEXT NOT NULL,
	reason TEXT NOT NULL,
	actor TEXT NOT NULL,
	management INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);`,
	},
	{
		// S141 mount registry: owner-approved storage locations.
		// Registration references discovered mounts by mountpoint; the
		// table holds approval metadata only, never mount facts, so
		// re-discovery never orphans validation logic.
		version: 9,
		name:    "storage registrations",
		sql: `
CREATE TABLE IF NOT EXISTS storage_registrations (
	mountpoint TEXT PRIMARY KEY,
	label TEXT NOT NULL,
	actor TEXT NOT NULL,
	added_at TEXT NOT NULL
);`,
	},
	{
		// S142 storage assignments: one mount per class. Classes share
		// mounts (different subdirectories, provisioned in S143), but
		// each class lives in exactly one place so data never scatters
		// across mounts under one class name.
		version: 10,
		name:    "storage assignments",
		sql: `
CREATE TABLE IF NOT EXISTS storage_assignments (
	class TEXT PRIMARY KEY,
	mountpoint TEXT NOT NULL,
	actor TEXT NOT NULL,
	created_at TEXT NOT NULL
);`,
	},
	{
		// S183 backup schedules: one interval per package with retention
		// counts and enablement. Runs execute through the operation
		// engine (results live there); wall-clock triggering belongs to
		// timers, not this table.
		version: 11,
		name:    "backup schedules",
		sql: `
CREATE TABLE IF NOT EXISTS backup_schedules (
	package TEXT PRIMARY KEY,
	interval_seconds INTEGER NOT NULL,
	retain INTEGER NOT NULL DEFAULT 0,
	enabled INTEGER NOT NULL DEFAULT 1,
	actor TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S200 login attempts: per-username failure counts with window
		// starts and lockout deadlines. Empty timestamps mean unset;
		// successful logins delete the row outright.
		version: 12,
		name:    "login attempts",
		sql: `
CREATE TABLE IF NOT EXISTS login_attempts (
	username TEXT PRIMARY KEY,
	failures INTEGER NOT NULL DEFAULT 0,
	first_failure_at TEXT NOT NULL DEFAULT '',
	locked_until TEXT NOT NULL DEFAULT ''
);`,
	},
	{
		// S204 SSO integrations: one recorded intent per application
		// with provider, protocol, and acting owner. Client
		// configuration inside apps belongs to actuation; this table
		// records what the wizard reviewed, replaceable per package.
		version: 13,
		name:    "sso integrations",
		sql: `
CREATE TABLE IF NOT EXISTS sso_integrations (
	package TEXT PRIMARY KEY,
	provider TEXT NOT NULL,
	protocol TEXT NOT NULL,
	actor TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S212 generated fingerprints: recorded hashes of managed
		// stack files per stack, re-baselined on every Homestead
		// write so later edits read as drift. Resolution only reads
		// this table; recording owns it.
		version: 14,
		name:    "generated fingerprints",
		sql: `
CREATE TABLE IF NOT EXISTS generated_fingerprints (
	stack TEXT NOT NULL,
	path TEXT NOT NULL,
	sha256 TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (stack, path)
);`,
	},
	{
		// S213 recorded content: viewing and restoring drift needs
		// the managed bytes, not just their hashes. Earlier rows
		// carry empty content until the next Homestead write
		// re-baselines them.
		version: 15,
		name:    "fingerprint content",
		sql:     `ALTER TABLE generated_fingerprints ADD COLUMN content TEXT NOT NULL DEFAULT '';`,
	},
	{
		// S223 connected domain: the single onboarded customer
		// domain per appliance (single row by construction).
		// Bootstrap slices after onboarding read it; the wizard
		// selection stays the input, this table the decision.
		version: 16,
		name:    "domain onboarding",
		sql: `
CREATE TABLE IF NOT EXISTS domain_onboarding (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	provider TEXT NOT NULL,
	zone TEXT NOT NULL,
	base TEXT NOT NULL,
	fqdn TEXT NOT NULL,
	actor TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S224 split-DNS state: the established zone, FQDN, and LAN
		// answer per appliance (single row by construction).
		// Re-establishing replaces; later bootstrap slices read it.
		version: 17,
		name:    "split DNS state",
		sql: `
CREATE TABLE IF NOT EXISTS split_dns_state (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	zone TEXT NOT NULL,
	fqdn TEXT NOT NULL,
	lan TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S225 overlay state: the reached overlay stage per
		// appliance (single row by construction) — provider plus
		// node addresses as JSON, "none" when local-only skips the
		// stage. Later bootstrap slices read it.
		version: 18,
		name:    "overlay state",
		sql: `
CREATE TABLE IF NOT EXISTS overlay_state (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	provider TEXT NOT NULL,
	addresses TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S226 TLS readiness: the decided certificate strategy per
		// appliance (single row by construction). Reaching readiness
		// decides; issuance belongs to later slices.
		version: 19,
		name:    "TLS readiness",
		sql: `
CREATE TABLE IF NOT EXISTS tls_readiness (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	fqdn TEXT NOT NULL,
	strategy TEXT NOT NULL,
	challenge TEXT NOT NULL DEFAULT '',
	dns_provider TEXT NOT NULL DEFAULT '',
	needs_ingress INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S227 exposure approvals: the recorded ownership decision
		// per route host (plan JSON plus actor). Firewall
		// composition expands every approval, so approving never
		// drops earlier routes.
		version: 20,
		name:    "exposure approvals",
		sql: `
CREATE TABLE IF NOT EXISTS exposure_approvals (
	host TEXT PRIMARY KEY,
	plan TEXT NOT NULL,
	actor TEXT NOT NULL,
	networks TEXT NOT NULL DEFAULT '[]',
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S228 public validation: the last verdict per route host
		// (pass plus failed check names). The dashboard shows
		// PUBLIC / HEALTHY only from a passing record; later runs
		// replace.
		version: 21,
		name:    "public validation",
		sql: `
CREATE TABLE IF NOT EXISTS public_validation (
	host TEXT PRIMARY KEY,
	passed INTEGER NOT NULL DEFAULT 0,
	failed TEXT NOT NULL DEFAULT '[]',
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S246 tunnel routes: one served hostname per row (tunnel
		// plus local origin service). Re-setup replaces; teardown
		// deletes. Secrets never land here — only the sealed
		// store holds the API token.
		version: 22,
		name:    "tunnel routes",
		sql: `
CREATE TABLE IF NOT EXISTS tunnel_routes (
	hostname TEXT PRIMARY KEY,
	tunnel_id TEXT NOT NULL,
	tunnel_name TEXT NOT NULL DEFAULT '',
	service TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S256 session transport: an indexed token-hash lookup replaces
		// the per-request full-table scan in auth.Verify (the S257 boundary
		// runs Verify on every request), plus the per-session CSRF hash and
		// the idle-timeout clock. Legacy rows start their idle clock at
		// creation.
		version: 23,
		name:    "session transport",
		sql: `
ALTER TABLE sessions ADD COLUMN csrf_hash BLOB;
ALTER TABLE sessions ADD COLUMN last_used_at TEXT NOT NULL DEFAULT '';
UPDATE sessions SET last_used_at = created_at;
CREATE UNIQUE INDEX IF NOT EXISTS sessions_token_hash_unique
	ON sessions(token_hash) WHERE token_hash IS NOT NULL;
CREATE INDEX IF NOT EXISTS sessions_identity ON sessions(identity_id);`,
	},
	{
		// S260 daemon scheduler: last-run and last-skip state per job, so
		// missed windows run once at startup and never burst (ADR-023).
		version: 24,
		name:    "scheduler state",
		sql: `
CREATE TABLE IF NOT EXISTS scheduler_jobs (
	job_id TEXT PRIMARY KEY,
	last_run_at TEXT NOT NULL DEFAULT '',
	last_operation_id INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	last_skip_at TEXT NOT NULL DEFAULT '',
	last_skip_due TEXT NOT NULL DEFAULT '',
	last_skip_blocking INTEGER NOT NULL DEFAULT 0
);`,
	},
	{
		// S258 secret re-key (ADR-021): each row records the key version
		// that sealed it. 0 means unversioned (pre-S258) and is always
		// read as version 1; internal/secret stamps those rows at start.
		version: 25,
		name:    "secret key version",
		sql:     `ALTER TABLE secrets ADD COLUMN key_version INTEGER NOT NULL DEFAULT 0;`,
	},
	{
		// S261 periodic drift scan: the single owner-set cadence row and
		// the latest scan result (both singletons, id = 1). Scan history
		// lives in operations and audit; these hold only current state.
		version: 26,
		name:    "drift scan",
		sql: `
CREATE TABLE IF NOT EXISTS drift_scan_schedule (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	interval_seconds INTEGER NOT NULL,
	enabled INTEGER NOT NULL,
	actor TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS drift_scan_latest (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	scanned_at TEXT NOT NULL,
	result TEXT NOT NULL
);`,
	},
	{
		// S263 certificate renewal check (ADR-024): the approved-issuance
		// fingerprint and public chain recorded with each certificate
		// issued through DNS01.Issue. Keys never land here.
		version: 27,
		name:    "certificate issuances",
		sql: `
CREATE TABLE IF NOT EXISTS cert_issuances (
	name TEXT PRIMARY KEY,
	fingerprint TEXT NOT NULL,
	chain_pem TEXT NOT NULL,
	issued_at TEXT NOT NULL
);`,
	},
	{
		// S264 release artifact verification (ADR-025): owner-managed
		// trusted keys (the embedded HAI key is tombstoned when removed),
		// installed counters for rollback protection, and the latest
		// verification record per platform component.
		version: 28,
		name:    "platform release verification",
		sql: `
CREATE TABLE IF NOT EXISTS platform_trust_keys (
	key_id TEXT PRIMARY KEY,
	public_key TEXT NOT NULL,
	label TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS platform_trust_removed (
	key_id TEXT PRIMARY KEY
);
CREATE TABLE IF NOT EXISTS platform_installed (
	component TEXT PRIMARY KEY,
	version TEXT NOT NULL,
	counter INTEGER NOT NULL,
	recorded_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS platform_releases (
	component TEXT PRIMARY KEY,
	version TEXT NOT NULL DEFAULT '',
	counter INTEGER NOT NULL DEFAULT 0,
	state TEXT NOT NULL,
	refusal TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	key_id TEXT NOT NULL DEFAULT '',
	sha256 TEXT NOT NULL DEFAULT '',
	override INTEGER NOT NULL DEFAULT 0,
	actor TEXT NOT NULL DEFAULT '',
	verified_at TEXT NOT NULL
);`,
	},
	{
		// S277 app data migration: Docker volumes left behind after a
		// migration onto S276 bind mounts. Removal is a separate owner
		// action, so each volume is tracked until removed.
		version: 29,
		name:    "app data migration old volumes",
		sql: `
CREATE TABLE IF NOT EXISTS app_data_old_volumes (
	volume TEXT PRIMARY KEY,
	package TEXT NOT NULL,
	service TEXT NOT NULL,
	target TEXT NOT NULL,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	state TEXT NOT NULL,
	actor TEXT NOT NULL DEFAULT '',
	migrated_at TEXT NOT NULL,
	removed_at TEXT NOT NULL DEFAULT ''
);`,
	},
	{
		// S271 backup recipients (ADR-022): owner-held age public keys
		// that every backup also encrypts to, and a record that the
		// recovery identity was exported (timestamp and actor only; the
		// exported value is never stored here).
		version: 30,
		name:    "backup recipients",
		sql: `
CREATE TABLE IF NOT EXISTS backup_recipients (
	fingerprint TEXT PRIMARY KEY,
	public_key TEXT NOT NULL UNIQUE,
	label TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS backup_identity_exports (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	fingerprint TEXT NOT NULL,
	actor TEXT NOT NULL,
	exported_at TEXT NOT NULL
);`,
	},
	{
		// S271 review: an export alone does not prove the owner holds the
		// key. The owner acknowledges storing it offline; only that
		// clears the doctor warning. Exports recorded before this
		// migration stay unacknowledged.
		version: 31,
		name:    "backup identity export acknowledgement",
		sql:     `ALTER TABLE backup_identity_exports ADD COLUMN acknowledged_at TEXT NOT NULL DEFAULT '';`,
	},
	{
		// S270 review: the edge reconciler records the table it last
		// wrote (one row). It owns exactly those hosts: only they are
		// removed as stale, and the dashboard and CLI read it back.
		version: 32,
		name:    "edge reconcile route table",
		sql: `
CREATE TABLE IF NOT EXISTS edge_routes (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	routes TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S265: platform update apply. The single-row marker describes an
		// apply in flight (written before the binary is replaced, read
		// and cleared by the next daemon start); the previous-binary
		// record names what manual restore (and S273 rollback) restores.
		version: 33,
		name:    "platform update apply marker and previous binary",
		sql: `
CREATE TABLE IF NOT EXISTS platform_apply_marker (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	op_id INTEGER NOT NULL,
	component TEXT NOT NULL,
	from_version TEXT NOT NULL,
	from_counter INTEGER NOT NULL,
	to_version TEXT NOT NULL,
	to_counter INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	binary_path TEXT NOT NULL,
	previous_path TEXT NOT NULL,
	previous_sha256 TEXT NOT NULL,
	override INTEGER NOT NULL DEFAULT 0,
	override_reason TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS platform_previous (
	component TEXT PRIMARY KEY,
	version TEXT NOT NULL,
	counter INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	path TEXT NOT NULL,
	recorded_at TEXT NOT NULL
);`,
	},
	{
		// ADR-027: the daemon stages and hands off to a privileged apply
		// unit, so the marker names the staged files, the listeners the
		// unit health-checks, and whether the owner allowed an older
		// release.
		version: 34,
		name:    "platform apply marker staged files for the apply unit",
		sql: `
-- The marker is transient (pending applies only), so the table is
-- rebuilt rather than altered: idempotent for rewound upgrade tests.
DROP TABLE IF EXISTS platform_apply_marker;
CREATE TABLE platform_apply_marker (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	op_id INTEGER NOT NULL,
	component TEXT NOT NULL,
	from_version TEXT NOT NULL,
	from_counter INTEGER NOT NULL,
	to_version TEXT NOT NULL,
	to_counter INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	binary_path TEXT NOT NULL,
	previous_path TEXT NOT NULL,
	previous_sha256 TEXT NOT NULL,
	override INTEGER NOT NULL DEFAULT 0,
	override_reason TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL,
	created_at TEXT NOT NULL,
	staged_artifact TEXT NOT NULL DEFAULT '',
	staged_checksums TEXT NOT NULL DEFAULT '',
	staged_signature TEXT NOT NULL DEFAULT '',
	allow_older INTEGER NOT NULL DEFAULT 0,
	listen TEXT NOT NULL DEFAULT '',
	socket_path TEXT NOT NULL DEFAULT ''
);`,
	},
	{
		// S273: the same apply unit performs manual rollback, so the
		// marker says which kind of run it carries.
		version: 35,
		name:    "platform apply marker kind for rollback",
		sql: `
DROP TABLE IF EXISTS platform_apply_marker;
CREATE TABLE platform_apply_marker (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	op_id INTEGER NOT NULL,
	component TEXT NOT NULL,
	from_version TEXT NOT NULL,
	from_counter INTEGER NOT NULL,
	to_version TEXT NOT NULL,
	to_counter INTEGER NOT NULL,
	sha256 TEXT NOT NULL,
	binary_path TEXT NOT NULL,
	previous_path TEXT NOT NULL,
	previous_sha256 TEXT NOT NULL,
	override INTEGER NOT NULL DEFAULT 0,
	override_reason TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL,
	created_at TEXT NOT NULL,
	staged_artifact TEXT NOT NULL DEFAULT '',
	staged_checksums TEXT NOT NULL DEFAULT '',
	staged_signature TEXT NOT NULL DEFAULT '',
	allow_older INTEGER NOT NULL DEFAULT 0,
	listen TEXT NOT NULL DEFAULT '',
	socket_path TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL DEFAULT 'apply'
);`,
	},
	{
		// S278 first certificate issuance (ADR-006, ADR-010): the
		// owner's approval of one previewed issuance plan per
		// certificate. Plans hold public facts only; keys never land here.
		version: 36,
		name:    "certificate issuance approvals",
		sql: `
CREATE TABLE IF NOT EXISTS cert_issuance_approvals (
	certificate TEXT PRIMARY KEY,
	digest TEXT NOT NULL,
	plan TEXT NOT NULL,
	actor TEXT NOT NULL,
	agreed_terms INTEGER NOT NULL,
	confirmed_production INTEGER NOT NULL,
	approved_at TEXT NOT NULL
);`,
	},
	{
		// S272 unattended certificate re-issue (ADR-024): the persisted
		// retry state of each certificate's renewal, so the consecutive
		// failure counter and next-attempt time survive restarts.
		version: 37,
		name:    "certificate renewal state",
		sql: `
CREATE TABLE IF NOT EXISTS cert_renewal_state (
	certificate TEXT PRIMARY KEY,
	attempts INTEGER NOT NULL DEFAULT 0,
	next_attempt_at TEXT NOT NULL DEFAULT '',
	last_attempt_at TEXT NOT NULL DEFAULT '',
	last_success_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	pending_reload INTEGER NOT NULL DEFAULT 0,
	account_recovery INTEGER NOT NULL DEFAULT 0
);`,
	},
	{
		// S272 review: the approval records the owner's renewal mode
		// (existing approvals default to auto, ADR-024) and each recorded
		// issuance the CA directory it came from.
		version: 38,
		name:    "certificate renewal mode and issuance directory",
		sql: `
ALTER TABLE cert_issuance_approvals ADD COLUMN renewal_mode TEXT NOT NULL DEFAULT 'auto';
ALTER TABLE cert_issuances ADD COLUMN directory TEXT NOT NULL DEFAULT '';`,
	},
	{
		// S279 (ADR-028): craft signing keys (a separate class from the
		// platform release keys), per-app counter baselines, the latest
		// verification verdict per app, and the locally built image
		// records the drift and install checks compare against.
		version: 39,
		name:    "craft build pipeline",
		sql: `
CREATE TABLE IF NOT EXISTS craft_trust_keys (
	key_id TEXT PRIMARY KEY,
	public_key TEXT NOT NULL,
	label TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS craft_trust_removed (
	key_id TEXT PRIMARY KEY
);
CREATE TABLE IF NOT EXISTS craft_baseline (
	app TEXT PRIMARY KEY,
	version TEXT NOT NULL,
	counter INTEGER NOT NULL,
	recorded_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS craft_verdicts (
	app TEXT PRIMARY KEY,
	version TEXT NOT NULL DEFAULT '',
	counter INTEGER NOT NULL DEFAULT 0,
	state TEXT NOT NULL,
	refusal TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	key_id TEXT NOT NULL DEFAULT '',
	override INTEGER NOT NULL DEFAULT 0,
	actor TEXT NOT NULL DEFAULT '',
	verified_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS craft_images (
	app TEXT NOT NULL,
	version TEXT NOT NULL,
	tag TEXT NOT NULL,
	image_id TEXT NOT NULL,
	counter INTEGER NOT NULL,
	key_id TEXT NOT NULL,
	artifact_sha256 TEXT NOT NULL,
	context_digest TEXT NOT NULL,
	manifest_sha256 TEXT NOT NULL,
	built_at TEXT NOT NULL,
	PRIMARY KEY (app, version)
);`,
	},
	{
		// S279 review: the baseline remembers the digests of the build
		// that set it, so an equal counter and version with different
		// digests can be refused (ADR-025 consistency).
		version: 40,
		name:    "craft baseline digests",
		sql: `
ALTER TABLE craft_baseline ADD COLUMN artifact_sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE craft_baseline ADD COLUMN context_digest TEXT NOT NULL DEFAULT '';`,
	},
	{
		// S280 (ADR-030): the persisted internal CA. Only PUBLIC material
		// lives here; the private key is a sys_ secret (ADR-021). One row:
		// the CA is minted once and never regenerated silently.
		version: 41,
		name:    "internal ca and local leaves",
		sql: `
CREATE TABLE IF NOT EXISTS internal_ca (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	cert_pem TEXT NOT NULL,
	fingerprint_sha256 TEXT NOT NULL,
	serial TEXT NOT NULL,
	subject TEXT NOT NULL,
	permitted_dns TEXT NOT NULL,
	not_before TEXT NOT NULL,
	not_after TEXT NOT NULL,
	generation INTEGER NOT NULL,
	previous_fingerprint TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS local_leaves (
	host TEXT PRIMARY KEY,
	cert_name TEXT NOT NULL,
	serial TEXT NOT NULL,
	fingerprint_sha256 TEXT NOT NULL,
	ca_fingerprint TEXT NOT NULL,
	not_before TEXT NOT NULL,
	not_after TEXT NOT NULL,
	issued_at TEXT NOT NULL
);`,
	},
	{
		// S254 (ADR-029, ADR-032): the Nextcloud link for craft file
		// storage. Non-secret fields only; the app password is the
		// sys_craftfiles_nextcloud secret (ADR-021). local-only rows are the
		// per-app opt-out, desired configuration mirrored to YAML.
		version: 42,
		name:    "craft file link",
		sql: `
CREATE TABLE IF NOT EXISTS craft_file_link (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	base_url TEXT NOT NULL,
	account TEXT NOT NULL,
	root TEXT NOT NULL,
	daemon_created INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS craft_file_local_only (
	app TEXT PRIMARY KEY,
	created_at TEXT NOT NULL
);`,
	},
	{
		// S286 (ADR-033): dashboard sign-in with Authentik. Sessions record
		// their method (password or oidc). sso_config is the applied
		// Authentik-side configuration (non-secret; the client secret and
		// the optional API token are sealed secrets, ADR-021). sso_plan is
		// the one pending plan and its digest-bound approval. sso_link is
		// the single owner link keyed by (issuer, sub). sso_state holds the
		// single-use state, nonce and PKCE verifier of in-flight flows.
		version: 43,
		name:    "dashboard sso",
		sql: `
ALTER TABLE sessions ADD COLUMN method TEXT NOT NULL DEFAULT 'password';
CREATE TABLE IF NOT EXISTS sso_config (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	spec TEXT NOT NULL,
	applied_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sso_plan (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	digest TEXT NOT NULL,
	spec TEXT NOT NULL,
	created_at TEXT NOT NULL,
	approved_digest TEXT NOT NULL DEFAULT '',
	approved_by TEXT NOT NULL DEFAULT '',
	approved_at TEXT NOT NULL DEFAULT '',
	keep_token INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS sso_link (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	issuer TEXT NOT NULL,
	sub TEXT NOT NULL,
	identity_id INTEGER NOT NULL,
	linked_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sso_state (
	state_hash BLOB PRIMARY KEY,
	kind TEXT NOT NULL,
	nonce TEXT NOT NULL,
	verifier TEXT NOT NULL,
	redirect_uri TEXT NOT NULL,
	identity_id INTEGER NOT NULL DEFAULT 0,
	actor TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL
);`,
	},
	{
		// S287 post-claim setup walkthrough (ADR-034): an appliance that was
		// already claimed when this migration runs is stamped legacy in the
		// resumable wizard store (id setup, non-sensitive payload), so the
		// dashboard never gates it behind the walkthrough. An appliance that
		// is unclaimed at this point (every fresh install, every factory
		// reset) gets no row and is a fresh one. Re-running is harmless:
		// an existing row is never replaced.
		version: 44,
		name:    "setup walkthrough legacy stamp",
		sql: `
INSERT OR IGNORE INTO wizard_state (wizard, step, payload, updated_at)
	SELECT 'setup', 'account', '{"origin":"legacy"}', strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
	WHERE EXISTS (SELECT 1 FROM appliance WHERE id = 1 AND state = 'CLAIMED');`,
	},
	{
		// S294 planned tunnel (ADR-037): the Cloudflare account and zone a
		// tunnel's routes were created under, derived from the hostname and
		// never shown, and the DNS records Homestead created for a tunnel.
		// Teardown deletes only those records.
		version: 45,
		name:    "tunnel account and owned dns records",
		sql: `
ALTER TABLE tunnel_routes ADD COLUMN account_id TEXT NOT NULL DEFAULT '';
ALTER TABLE tunnel_routes ADD COLUMN zone_id TEXT NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS tunnel_dns_records (
	record_id TEXT PRIMARY KEY,
	zone_id TEXT NOT NULL,
	hostname TEXT NOT NULL,
	tunnel_id TEXT NOT NULL,
	created_at TEXT NOT NULL
);`,
	},
	{
		version: 46,
		name:    "tunnel replaced dns records",
		sql: `
CREATE TABLE IF NOT EXISTS tunnel_replaced_records (
	record_id TEXT NOT NULL,
	tunnel_id TEXT NOT NULL,
	zone_id TEXT NOT NULL,
	type TEXT NOT NULL,
	name TEXT NOT NULL,
	content TEXT NOT NULL,
	proxied INTEGER NOT NULL DEFAULT 0,
	ttl INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	PRIMARY KEY (tunnel_id, record_id)
);`,
	},
	{
		version: 47,
		name:    "tunnel replaced dns record comment",
		sql:     `ALTER TABLE tunnel_replaced_records ADD COLUMN comment TEXT NOT NULL DEFAULT '';`,
	},
	{
		// S295 (ADR-039): the optional appliance resolver for `.lan`
		// names; off until the owner approves its plan.
		version: 48,
		name:    "local resolver",
		sql: `CREATE TABLE local_resolver (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	enabled INTEGER NOT NULL DEFAULT 0,
	actor TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);`,
	},
	{
		// S297 (ADR-039 §2): the one nightly backup policy for every
		// stateful app. No row until the owner approves a plan.
		version: 49,
		name:    "backup policy",
		sql: `CREATE TABLE backup_policy (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	time_of_day TEXT NOT NULL,
	retain INTEGER NOT NULL,
	enabled INTEGER NOT NULL,
	actor TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);`,
	},
	{
		version: 50,
		name:    "app sign-in",
		// One row per app signed in through Authentik (S298): what was
		// applied, so a changed app name shows as a re-plan. The client
		// secret lives in the secret store, never here.
		sql: `CREATE TABLE app_sign_in (
	package TEXT PRIMARY KEY,
	adapter TEXT NOT NULL,
	client_id TEXT NOT NULL,
	issuer TEXT NOT NULL,
	redirect_uris TEXT NOT NULL,
	plugin_version TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);`,
	},
	{
		version: 51,
		name:    "tunnel zone name",
		// The zone's name beside its ID (S302), so an adopted tunnel
		// without a setup domain still proposes app public names. Filled
		// when a tunnel or public-name plan is applied.
		sql: `ALTER TABLE tunnel_routes ADD COLUMN zone_name TEXT NOT NULL DEFAULT '';`,
	},
	{
		version: 52,
		name:    "app sign-in access",
		// The groups and bindings the last app sign-in apply set up
		// (S314, ADR-043). Empty on a sign-in from before: open to every
		// Authentik user until a re-plan is approved.
		sql: `ALTER TABLE app_sign_in ADD COLUMN access TEXT NOT NULL DEFAULT '';`,
	},
	{
		version: 53,
		name:    "people",
		// The household's people and the apps each is granted (S317,
		// ADR-043 section 4). authentik_pk is the Authentik user; origin is
		// created (Homestead made the user) or adopted. Nothing secret.
		sql: `CREATE TABLE people (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	display_name TEXT NOT NULL,
	username TEXT NOT NULL,
	email TEXT NOT NULL DEFAULT '',
	authentik_pk INTEGER NOT NULL,
	state TEXT NOT NULL DEFAULT 'active',
	origin TEXT NOT NULL DEFAULT 'created',
	created_by TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE people_grants (
	person_id INTEGER NOT NULL,
	app TEXT NOT NULL,
	role TEXT NOT NULL,
	PRIMARY KEY (person_id, app)
);`,
	},
	{
		version: 54,
		name:    "app setup",
		// The setup the owner approved with an app's install (S324,
		// ADR-048): one row per app, its status, and a JSON record of the
		// approved digests, the routes, the public request, the people to
		// grant and each step's state. Never a token or secret.
		sql: `CREATE TABLE app_setup (
	app TEXT PRIMARY KEY,
	status TEXT NOT NULL,
	record TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`,
	},
	{
		version: 55,
		name:    "authentik step-up",
		// S334 (ADR-049 §1): an oidc session stepped up by a fresh
		// Authentik sign-in on the public dashboard name carries the
		// expiry of that step-up. A step-up flow's state is bound to the
		// session that started it and carries the dashboard path to
		// return to.
		sql: `ALTER TABLE sessions ADD COLUMN stepped_up_until TEXT NOT NULL DEFAULT '';
ALTER TABLE sso_state ADD COLUMN session_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sso_state ADD COLUMN return_to TEXT NOT NULL DEFAULT '';`,
	},
	{
		version: 56,
		name:    "person sessions",
		// S338 (ADR-050 §1): a session carries a role. "owner" is every
		// session before this one; "person" is a People record's session
		// and has person_id and no identity. A person's Authentik uid (the
		// OIDC subject under hashed_user_id) is kept on the record, taken
		// from Authentik when the person is created, adopted or read back.
		sql: `ALTER TABLE sessions ADD COLUMN role TEXT NOT NULL DEFAULT 'owner';
ALTER TABLE sessions ADD COLUMN person_id INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS sessions_person ON sessions(person_id) WHERE person_id != 0;
ALTER TABLE people ADD COLUMN authentik_uid TEXT NOT NULL DEFAULT '';`,
	},
	{
		version: 57,
		name:    "everything purges",
		// S427 (ADR-058 section 1): a purge of a removed person's Everything
		// sharing that has not succeeded yet (the app's container was
		// stopped). Rows are deleted when the purge succeeds.
		sql: `CREATE TABLE everything_purges (
	app TEXT NOT NULL,
	username TEXT NOT NULL,
	subject TEXT NOT NULL,
	requested_at TEXT NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (app, username, subject)
);`,
	},
	{
		// S479 (ADR-061): the old public name an app move is removing. The
		// row is written when the move starts and deleted when the name is
		// gone, so a move that stopped halfway can be finished and Doctor
		// can say which app the leftover name belonged to.
		version: 58,
		name:    "app move pending public name",
		sql: `CREATE TABLE IF NOT EXISTS app_move_pending (
	app TEXT PRIMARY KEY,
	hostname TEXT NOT NULL,
	tunnel_id TEXT NOT NULL,
	started_at TEXT NOT NULL
);`,
	},
	{
		// S505: the last background re-wrap of backups to the recovery key
		// (one row, JSON summary of file counts and paths; never a key). A
		// rotation writes it incomplete so a pending re-wrap survives a
		// restart or an unmounted destination.
		version: 59,
		name:    "backup rewrap state",
		sql: `CREATE TABLE IF NOT EXISTS backup_rewrap_state (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	summary TEXT NOT NULL
);`,
	},
	{
		// S511: approval binds a Debian package transaction to the exact
		// simulated APT plan shown to the owner before handoff.
		version: 60,
		name:    "platform package update plan digest",
		sql:     `ALTER TABLE platform_apply_marker ADD COLUMN plan_digest TEXT NOT NULL DEFAULT '';`,
	},
	{
		// S529: the last recorded update check per package, so the catalog
		// can say "Update ready" without asking any registry.
		version: 61,
		name:    "update check results",
		sql: `CREATE TABLE IF NOT EXISTS update_checks (
	package TEXT PRIMARY KEY,
	available INTEGER NOT NULL,
	version TEXT NOT NULL DEFAULT '',
	checked_at TEXT NOT NULL
);`,
	},
	{
		// S545 (ADR-033 amendment): the Authentik account a link callback
		// returned waits here until the owner confirms it. One row per
		// identity; a newer callback replaces it.
		version: 62,
		name:    "pending sso link",
		sql: `CREATE TABLE IF NOT EXISTS sso_link_pending (
	identity_id INTEGER PRIMARY KEY,
	issuer TEXT NOT NULL,
	sub TEXT NOT NULL,
	username TEXT NOT NULL DEFAULT '',
	email TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL
);`,
	},
	{
		// S553 (ADR-066): 0 is a row sealed with no AAD, 1 is sealed with
		// the secret name bound. The daemon re-seals 0 rows on start.
		version: 63,
		name:    "secrets bound to name",
		sql:     `ALTER TABLE secrets ADD COLUMN aad INTEGER NOT NULL DEFAULT 0;`,
	},
	{
		// S554 (ADR-067): each audit entry carries the hash of the one
		// before it and its own, and the last copy written to backup
		// storage is recorded. Existing rows are chained in id order by
		// chainExistingAudit, in this transaction.
		version: 64,
		name:    "audit hash chain",
		sql: `ALTER TABLE audit_entries ADD COLUMN prev_hash BLOB;
ALTER TABLE audit_entries ADD COLUMN hash BLOB;
CREATE TABLE IF NOT EXISTS audit_copy_state (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	last_id INTEGER NOT NULL,
	last_hash BLOB NOT NULL,
	copied_at TEXT NOT NULL,
	last_error TEXT NOT NULL DEFAULT ''
);`,
		after: chainExistingAudit,
	},
	{
		// S563 (ADR-070): the old data directory a database major upgrade
		// keeps is recorded with its expiry so the daemon removes it after
		// 14 days. removed_at is set when the directory is gone.
		version: 65,
		name:    "retained database data",
		sql: `CREATE TABLE IF NOT EXISTS retained_database_data (
	id INTEGER PRIMARY KEY,
	package TEXT NOT NULL,
	service TEXT NOT NULL,
	engine TEXT NOT NULL,
	old_major INTEGER NOT NULL,
	new_major INTEGER NOT NULL,
	data_dir TEXT NOT NULL,
	path TEXT NOT NULL UNIQUE,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	removed_at TEXT
);`,
	},
	{
		// S567 (ADR-071): whether Homestead keeps monitors in Uptime Kuma,
		// how the last run went, and every monitor's last state. pending is
		// a JSON list of changes that wait for a verified Kuma version.
		version: 66,
		name:    "monitoring",
		sql: `CREATE TABLE IF NOT EXISTS monitoring (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	enabled INTEGER NOT NULL DEFAULT 0,
	actor TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT '',
	synced_at TEXT NOT NULL DEFAULT '',
	kuma_version TEXT NOT NULL DEFAULT '',
	verified INTEGER NOT NULL DEFAULT 1,
	pending TEXT NOT NULL DEFAULT '[]',
	error TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS monitor_states (
	ref TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	type TEXT NOT NULL,
	managed INTEGER NOT NULL,
	status TEXT NOT NULL,
	message TEXT NOT NULL DEFAULT '',
	since TEXT NOT NULL
);`,
	},
	{
		// S568: alerts (ADR-071 sections 2 and 4). operations.app is the
		// package an operation changes, or * for all of them. alert_states is
		// what was last told about each subject; alert_choices is one person's
		// switch for one subject, with person 0 for the owner.
		version: 67,
		name:    "alerts",
		sql: `ALTER TABLE operations ADD COLUMN app TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS operations_app ON operations (app) WHERE app != '';
CREATE TABLE IF NOT EXISTS alert_states (
	subject TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	told TEXT NOT NULL,
	seen TEXT NOT NULL DEFAULT '',
	seen_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS alert_events (
	id INTEGER PRIMARY KEY,
	subject TEXT NOT NULL,
	title TEXT NOT NULL,
	state TEXT NOT NULL,
	at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS alert_choices (
	person_id INTEGER NOT NULL,
	subject TEXT NOT NULL,
	enabled INTEGER NOT NULL,
	PRIMARY KEY (person_id, subject)
);`,
	},
	{
		// S569: delivery (ADR-071 section 5). alert_devices are the browsers
		// that get push messages; alert_outbox is what is not delivered yet.
		version: 68,
		name:    "alert delivery",
		sql: `CREATE TABLE IF NOT EXISTS alert_devices (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	person_id INTEGER NOT NULL,
	name TEXT NOT NULL,
	endpoint TEXT NOT NULL UNIQUE,
	p256dh TEXT NOT NULL,
	auth TEXT NOT NULL,
	created_at TEXT NOT NULL,
	failed_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS alert_outbox (
	id INTEGER PRIMARY KEY,
	device_id INTEGER NOT NULL,
	events TEXT NOT NULL,
	created_at TEXT NOT NULL,
	next_at TEXT NOT NULL,
	tries INTEGER NOT NULL DEFAULT 0
);`,
	},
	{
		// S571: email (ADR-071 section 5). An alert_devices row is now a
		// browser or an email address; address is only the owner's, a
		// person's is read from people. The password is a sealed secret.
		version: 69,
		name:    "alert email",
		sql: `ALTER TABLE alert_devices ADD COLUMN kind TEXT NOT NULL DEFAULT 'push';
ALTER TABLE alert_devices ADD COLUMN address TEXT NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS mail_server (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	host TEXT NOT NULL,
	port INTEGER NOT NULL,
	security TEXT NOT NULL,
	username TEXT NOT NULL,
	sender TEXT NOT NULL
);`,
	},
	{
		// S572: ntfy (ADR-071 section 5). iphone is the owner's choice to
		// tell ntfy.sh that a message waits, which iPhones need.
		version: 70,
		name:    "ntfy settings",
		sql: `CREATE TABLE IF NOT EXISTS ntfy_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	iphone INTEGER NOT NULL
);`,
	},
}

// Store is an open, migrated operational database.
type Store struct {
	db *sql.DB
}

// Open opens (creating if absent) the database at path and migrates it to
// CurrentVersion. Writes serialize through a single connection; WAL mode
// keeps readers unblocked and busy_timeout absorbs transient locks.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.applyPragmas(); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) applyPragmas() error {
	// busy_timeout goes first: switching journal_mode needs a lock, and
	// without a timeout a writer still finishing (a previous process or
	// connection) fails the open with SQLITE_BUSY instead of waiting.
	for _, pragma := range []string{
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
	} {
		if _, err := s.db.Exec(pragma); err != nil {
			return fmt.Errorf("store: pragma %q: %w", pragma, err)
		}
	}
	return nil
}

func (s *Store) migrate() error {
	const initLedger = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);`
	if _, err := s.db.Exec(initLedger); err != nil {
		return fmt.Errorf("store: init migration ledger: %w", err)
	}
	var applied int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&applied); err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	for _, m := range migrations {
		if m.version <= applied {
			continue
		}
		if err := s.applyMigration(m); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(m migration) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: migration %d begin: %w", m.version, err)
	}
	defer tx.Rollback() // no-op after successful Commit
	if _, err := tx.Exec(m.sql); err != nil {
		return fmt.Errorf("store: migration %d (%s): %w", m.version, m.name, err)
	}
	if m.after != nil {
		if err := m.after(tx); err != nil {
			return fmt.Errorf("store: migration %d (%s): %w", m.version, m.name, err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO schema_migrations (version, name) VALUES (?, ?)`, m.version, m.name); err != nil {
		return fmt.Errorf("store: record migration %d: %w", m.version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: migration %d commit: %w", m.version, err)
	}
	return nil
}

// SchemaVersion reports the highest applied migration version.
func (s *Store) SchemaVersion() (int, error) {
	var version int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version); err != nil {
		return 0, fmt.Errorf("store: read schema version: %w", err)
	}
	return version, nil
}

// DB exposes the underlying handle for domain packages owned by later slices.
func (s *Store) DB() *sql.DB {
	return s.db
}

// Close releases the database.
func (s *Store) Close() error {
	return s.db.Close()
}
