package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"filippo.io/age"

	"homestead/internal/discover"
	"homestead/internal/operation"
	"homestead/internal/storage"
)

// Source is one data tree to capture: a registered mount plus the
// package-relative path beneath it, mirroring provisioning so backup
// and provision always name the same roots.
//
// Class optionally names the storage class of the mount. A package can
// hold data on several mounts (S276: application and bulk), and every
// mount's tree shares the package-relative Path, so classed sources
// land at <run>/<class>/<path> and run as step "backup:<class>:<path>".
// Unclassed sources keep the original single-source layout
// (<run>/<path>), which restore still reads from older runs.
type Source struct {
	Mountpoint string
	Path       string
	Class      storage.Class
	// Sensitive marks a tree holding secret material (S266 secret
	// files): it is only ever backed up encrypted, and restore forces
	// its files to 0600.
	Sensitive bool
	// Exclude lists subdirectories (relative to the source tree) whose
	// contents are left out of the copy: the directory itself is kept
	// so modes and owners survive, but its files are not read. Used for
	// live database directories a database export already covers.
	Exclude []string
}

// Entry names the source inside a run: the manifest entry key and the
// run-relative destination.
func (s Source) Entry() string {
	if s.Class == "" {
		return s.Path
	}
	return string(s.Class) + "/" + s.Path
}

// StepName names the copy step, unique per entry.
func (s Source) StepName() string {
	if s.Class == "" {
		return "backup:" + s.Path
	}
	return "backup:" + string(s.Class) + ":" + s.Path
}

// validateSources checks every source and refuses entries that would
// share a destination: two trees written to one subpath would merge
// silently, so the run fails before copying anything.
func validateSources(sources []Source, encrypted bool) error {
	seen := map[string]bool{}
	for i := range sources {
		if err := sources[i].Validate(); err != nil {
			return fmt.Errorf("backup: source #%d: %w", i, err)
		}
		if sources[i].Sensitive && !encrypted {
			return fmt.Errorf("backup: source %q holds secrets and is only backed up encrypted", sources[i].Entry())
		}
		entry := sources[i].Entry()
		if seen[entry] {
			return fmt.Errorf("backup: sources share the destination %q; give each mount a distinct class", entry)
		}
		seen[entry] = true
	}
	return nil
}

// Validate checks source shape: absolute mounts, relative contained
// paths, never roots.
func (s Source) Validate() error {
	if s.Mountpoint == "" || s.Mountpoint[0] != '/' {
		return fmt.Errorf("backup: source mountpoint must be absolute")
	}
	if s.Class != "" && (strings.Contains(string(s.Class), "/") || s.Class == "." || s.Class == "..") {
		return fmt.Errorf("backup: source class %q must be a plain name", s.Class)
	}
	if s.Path == "" || s.Path[0] == '/' || s.Path == "." {
		return fmt.Errorf("backup: source path must be a relative subdirectory")
	}
	cleaned := filepath.Clean(s.Path)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return fmt.Errorf("backup: source path %q must stay inside its mount", s.Path)
	}
	for _, exclude := range s.Exclude {
		c := filepath.Clean(exclude)
		if exclude == "" || filepath.IsAbs(exclude) || c == "." || c == ".." || strings.HasPrefix(c, "../") {
			return fmt.Errorf("backup: source exclude %q must be a subdirectory inside the tree", exclude)
		}
	}
	return nil
}

// timestampLayout names backup roots sortable and unambiguous in UTC.
const timestampLayout = "20060102T150405Z"

// Manifest records one backup run for restore planners (S185): what,
// from where, and when. Written last, so its presence marks completion.
// Sources maps each entry to its origin mountpoint, so restores can
// default targets to original locations without guessing.
type Manifest struct {
	Package string            `json:"package"`
	Created string            `json:"created_at"`
	Entries []string          `json:"entries"`
	Files   int               `json:"files"`
	Sources map[string]string `json:"sources"`
	// Paths maps each classed entry to its package-relative path on
	// the origin mount (restore target = mountpoint + path). Absent
	// for older runs, where the entry is the path itself.
	Paths map[string]string `json:"paths,omitempty"`
	// Warnings records conditions the source guard tolerated (empty
	// declared paths, image volumes the catalog does not declare), so
	// a restore planner or owner can see what the run did not cover.
	Warnings []string `json:"warnings,omitempty"`
	// FormatVersion is 2 for encrypted runs (S259, ADR-022); absent in
	// runs from earlier versions, which are plaintext (format 1). The
	// manifest itself stays readable plaintext in every format and
	// carries non-secret metadata only.
	FormatVersion int `json:"format_version,omitempty"`
	// Encrypted reports whether the run's data is age-encrypted.
	Encrypted bool `json:"encrypted"`
	// Archives maps each entry to its encrypted artifact, relative to
	// the run directory. Absent for plaintext runs.
	Archives map[string]string `json:"archives,omitempty"`
	// Database records where a SQLite export belongs on restore (S543).
	// Absent for server-database runs and for runs from earlier versions,
	// which restore as they always did.
	Database *DatabaseRecord `json:"database,omitempty"`
}

// DatabaseRecord ties a run's SQLite snapshot (Entry) to the file tree
// (Tree, an entry) holding the live database at Path, relative to that
// tree: restore puts the snapshot over the restored live file.
type DatabaseRecord struct {
	Entry string `json:"entry"`
	Tree  string `json:"tree"`
	Path  string `json:"path"`
}

// Format returns the run's format version, defaulting old manifests to
// plaintext.
func (m Manifest) Format() int {
	if m.FormatVersion == 0 {
		return FormatPlaintext
	}
	return m.FormatVersion
}

// runState carries per-run facts between steps: file counts recorded
// while archiving, because encrypted trees cannot be re-walked.
type runState struct {
	mu       sync.Mutex
	files    map[string]int
	warnings []string
}

// warn records a condition the run tolerated; it lands in the manifest.
func (r *runState) warn(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warnings = append(r.warnings, fmt.Sprintf(format, args...))
}

func (r *runState) warned() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.warnings...)
}

func (r *runState) record(entry string, n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.files == nil {
		r.files = map[string]int{}
	}
	r.files[entry] = n
}

func (r *runState) count(entry string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.files[entry]
}

// stamp the manifest's format fields for a run.
func (m *Manifest) markFormat(recipients []age.Recipient, dbEntry string) {
	if len(recipients) == 0 {
		m.FormatVersion = FormatPlaintext
		return
	}
	m.FormatVersion, m.Encrypted = CurrentFormat, true
	m.Archives = map[string]string{}
	for _, entry := range m.Entries {
		m.Archives[entry] = entry + ArchiveSuffix
		if entry == dbEntry {
			m.Archives[entry] = entry + FileSuffix
		}
	}
}

// ErrDestinationUnavailable marks a destination fault that may clear by
// itself (mount not accessible, read-only, or absent from discovery), as
// opposed to a configuration fault such as no backup class assignment.
var ErrDestinationUnavailable = errors.New("backup: destination unavailable")

// ResolveDestination finds the backup root: the backup-class
// assignment's mountpoint, re-checked against live facts (present,
// serving usage, writable) because assignments age and mounts
// vanish. Unassigned backup classes fail instead of guessing.
func ResolveDestination(assignments *storage.Assignments, discovered discover.Storage) (string, error) {
	assignment, err := assignments.Get(storage.ClassBackup)
	if err != nil {
		return "", fmt.Errorf("backup: no backup class assignment: %w", err)
	}
	for _, mount := range discovered.Mounts {
		if mount.Mountpoint != assignment.Mountpoint {
			continue
		}
		if !mount.Accessible {
			return "", fmt.Errorf("%w: backup: destination %q serves no usage data", ErrDestinationUnavailable, mount.Mountpoint)
		}
		if mount.ReadOnly {
			return "", fmt.Errorf("%w: backup: destination %q is read-only", ErrDestinationUnavailable, mount.Mountpoint)
		}
		return mount.Mountpoint, nil
	}
	return "", fmt.Errorf("%w: backup: destination %q absent from discovery", ErrDestinationUnavailable, assignment.Mountpoint)
}

// copyTree replicates src into dst preserving modes: directories
// created, files copied, and symlinks recreated as links only when
// they are relative and stay inside the tree (applications ship such
// links in their code trees, e.g. Nextcloud's .license files); any
// other symlink is refused because it escapes on restore. Links are
// never followed. Missing sources fail loudly; typos must not read as
// empty backups.
func copyTree(src, dst string) (int, error) {
	files, _, err := copyTreeOpts(src, dst, nil)
	return files, err
}

// walkHook runs at the start of every walk callback; tests use it to
// delete files after the directory was listed, as a live database does.
var walkHook func(path string)

// treeStats counts what a tree walk tolerated.
type treeStats struct {
	// Vanished is how many files disappeared between listing and
	// reading (live databases drop temp files constantly) and were
	// skipped instead of failing the run.
	Vanished int
}

// excludeSet normalizes exclusion paths for lookup by slash-relative name.
func excludeSet(exclude []string) map[string]bool {
	set := map[string]bool{}
	for _, e := range exclude {
		set[filepath.ToSlash(filepath.Clean(e))] = true
	}
	return set
}

func copyTreeOpts(src, dst string, exclude []string) (int, treeStats, error) {
	var stats treeStats
	skip := excludeSet(exclude)
	info, err := os.Stat(src)
	if err != nil {
		return 0, stats, fmt.Errorf("backup: source %q: %w", src, err)
	}
	if !info.IsDir() {
		return 0, stats, fmt.Errorf("backup: source %q is not a directory", src)
	}
	files := 0
	walk := func(path string, entry fs.DirEntry, err error) error {
		if walkHook != nil {
			walkHook(path)
		}
		if err != nil {
			if path != src && errors.Is(err, fs.ErrNotExist) {
				stats.Vanished++
				return nil
			}
			return err
		}
		relative, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, relative)
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			stats.Vanished++
			return nil
		}
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if err := copySymlink(src, path, target); err != nil {
				if sourceVanished(err) {
					stats.Vanished++
					return nil
				}
				return err
			}
			files++
			return chownLike(target, info)
		}
		if entry.IsDir() {
			if err := os.MkdirAll(target, info.Mode().Perm()); err != nil {
				return err
			}
			if err := chownLike(target, info); err != nil {
				return err
			}
			if skip[filepath.ToSlash(relative)] {
				return fs.SkipDir
			}
			return nil
		}
		if err := copyFile(path, target, entry); err != nil {
			if sourceVanished(err) {
				stats.Vanished++
				return nil
			}
			return err
		}
		files++
		return chownLike(target, info)
	}
	if err := filepath.WalkDir(src, walk); err != nil {
		return 0, stats, err
	}
	return files, stats, nil
}

// chownLike gives dst the owner and group of the copied entry, so a
// restored database directory keeps the uid its container needs
// (postgres refuses a data directory owned by anyone else). Only root
// can chown; other callers keep their own identity.
func chownLike(dst string, info fs.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || os.Geteuid() != 0 {
		return nil
	}
	if err := os.Lchown(dst, int(stat.Uid), int(stat.Gid)); err != nil {
		return fmt.Errorf("backup: chown %q: %w", dst, err)
	}
	return nil
}

// sourceError tags a failure that happened on the source side of a copy.
// Only those may be tolerated as vanished files: a missing destination
// directory is a real failure, not a live file disappearing.
type sourceError struct{ err error }

func (e sourceError) Error() string { return e.err.Error() }
func (e sourceError) Unwrap() error { return e.err }

func sourceSide(err error) error { return sourceError{err} }

// sourceVanished reports a source-side open, stat or readlink that
// found the file gone.
func sourceVanished(err error) bool {
	var se sourceError
	return errors.As(err, &se) && errors.Is(err, fs.ErrNotExist)
}

// copySymlink recreates a link that is relative and resolves inside
// root, lexically, without following it.
func copySymlink(root, path, dst string) error {
	link, err := os.Readlink(path)
	if err != nil {
		return sourceSide(err)
	}
	resolved := filepath.Join(filepath.Dir(path), link)
	inside, err := filepath.Rel(root, resolved)
	if filepath.IsAbs(link) || err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return fmt.Errorf("backup: symlink at %q refused", path)
	}
	return os.Symlink(link, dst)
}

// copyFile replicates one regular file with its mode.
func copyFile(src, dst string, entry fs.DirEntry) error {
	info, err := entry.Info()
	if err != nil {
		return sourceSide(err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("backup: %q is not a regular file", src)
	}
	in, err := os.Open(src)
	if err != nil {
		return sourceSide(err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// Request scopes one backup run: the package name, source trees, and
// the resolved destination root. Timestamps name runs at execution,
// never at planning, so previews never promise times.
type Request struct {
	Package     string
	Sources     []Source
	Destination string
	// Recipients encrypt the run (age). Empty writes the legacy
	// plaintext layout, which sensitive sources refuse.
	Recipients []age.Recipient
}

// Validate checks the request shape.
func (r Request) Validate() error {
	if r.Package == "" {
		return fmt.Errorf("backup: package must not be empty")
	}
	if r.Destination == "" || r.Destination[0] != '/' {
		return fmt.Errorf("backup: destination must be absolute")
	}
	if len(r.Sources) == 0 {
		return fmt.Errorf("backup: at least one source is required")
	}
	return validateSources(r.Sources, len(r.Recipients) > 0)
}

// Definition plans a backup run: one copy step per source plus a
// closing manifest write, failing fast with the offending source
// named. Runs sort under destination/package/timestamp; the manifest
// landing last marks completion for restore planners.
func Definition(request Request, now func() time.Time) (operation.Definition, error) {
	if err := request.Validate(); err != nil {
		return operation.Definition{}, err
	}
	if now == nil {
		now = time.Now
	}
	def := operation.Definition{Type: "backup.run"}
	state := &runState{}
	var stamp string
	stampFor := func() string {
		if stamp == "" {
			stamp = now().UTC().Format(timestampLayout)
		}
		return stamp
	}
	for i := range request.Sources {
		source := request.Sources[i]
		def.Steps = append(def.Steps, operation.StepDef{
			Name: source.StepName(),
			Run: func(ctx context.Context) error {
				root := filepath.Join(request.Destination, request.Package, stampFor())
				n, err := copySource(root, source, request.Recipients, state)
				state.record(source.Entry(), n)
				return err
			},
		})
	}
	def.Steps = append(def.Steps, operation.StepDef{
		Name: "write-manifest",
		Run: func(ctx context.Context) error {
			return writeManifest(request, stampFor(), state)
		},
	})
	def.Cleanup = func() {
		if stamp != "" {
			cleanupPartial(filepath.Join(request.Destination, request.Package, stamp))
		}
	}
	return def, nil
}

// copySource replicates one source tree into its run root, refusing
// symlinked roots before walking: a linked root would back up the
// target tree under a false name. With recipients the tree becomes one
// encrypted tar stream (<entry>.tar.age) and nothing is written in
// plaintext; it returns the file count and notes files that vanished
// mid-copy in state (nil is allowed).
func copySource(root string, source Source, recipients []age.Recipient, state *runState) (int, error) {
	full := filepath.Join(source.Mountpoint, source.Path)
	if info, err := os.Lstat(full); err != nil {
		return 0, fmt.Errorf("backup: source %q: %w", source.Path, err)
	} else if info.Mode()&os.ModeSymlink != 0 {
		return 0, fmt.Errorf("backup: source %q is a symlink: refused", source.Path)
	}
	if source.Sensitive && len(recipients) == 0 {
		return 0, fmt.Errorf("backup: source %q holds secrets and is only backed up encrypted", source.Entry())
	}
	dst := filepath.Join(root, source.Entry())
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, fmt.Errorf("backup: %w", err)
	}
	var n int
	var stats treeStats
	var err error
	if len(recipients) > 0 {
		n, stats, err = archiveTreeOpts(full, dst+ArchiveSuffix, recipients, source.Exclude)
	} else {
		n, stats, err = copyTreeOpts(full, dst, source.Exclude)
	}
	if err == nil && stats.Vanished > 0 && state != nil {
		state.warn("%d file(s) vanished while copying %s and were skipped (live files changing during the copy)", stats.Vanished, source.Entry())
	}
	return n, err
}

// writeManifest records the completed run: entries plus file counts
// re-walked from disk, so the manifest describes what landed, not
// what was planned.
func writeManifest(request Request, stamp string, state *runState) error {
	root := filepath.Join(request.Destination, request.Package, stamp)
	manifest := Manifest{Package: request.Package, Created: stamp, Sources: map[string]string{}, Warnings: state.warned()}
	for _, source := range request.Sources {
		manifest.recordSource(source)
		manifest.Files += countEntry(root, source.Entry(), len(request.Recipients) > 0, state)
	}
	manifest.markFormat(request.Recipients, "")
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("backup: manifest: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(root, "backup.json"), raw, 0o644); err != nil {
		return fmt.Errorf("backup: manifest: %w", err)
	}
	return nil
}

// recordSource adds one file source to the manifest: entry, origin
// mount, and (for classed entries) the original relative path.
func (m *Manifest) recordSource(source Source) {
	entry := source.Entry()
	m.Entries = append(m.Entries, entry)
	m.Sources[entry] = source.Mountpoint
	if source.Class != "" {
		if m.Paths == nil {
			m.Paths = map[string]string{}
		}
		m.Paths[entry] = source.Path
	}
}

// countEntry counts an entry's files: recorded while archiving for
// encrypted runs, re-walked from disk for plaintext ones.
func countEntry(root, entry string, encrypted bool, state *runState) int {
	if encrypted {
		return state.count(entry)
	}
	count := 0
	_ = filepath.WalkDir(filepath.Join(root, entry), func(path string, dirEntry fs.DirEntry, err error) error {
		if err == nil && !dirEntry.IsDir() {
			count++
		}
		return nil
	})
	return count
}

// writeFileAtomic writes data via temp file, fsync, and rename, then
// syncs the directory: a manifest either exists complete or not at all,
// which is what marks a run restorable.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".backup-manifest-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(mode); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// runComplete reports whether a run directory holds a readable manifest:
// the only evidence a run finished.
func runComplete(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "backup.json"))
	if err != nil {
		return false
	}
	var manifest Manifest
	return json.Unmarshal(raw, &manifest) == nil && manifest.Package != ""
}

// cleanupPartial removes a run directory that never got its manifest, so
// an interrupted backup leaves nothing that could count as a run.
func cleanupPartial(root string) {
	if root != "" && !runComplete(root) {
		_ = os.RemoveAll(root)
	}
}
