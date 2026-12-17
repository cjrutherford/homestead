package backup

import (
	"database/sql"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"filippo.io/age"
)

// PlannedSnapshot is a SQLite database restored from the run's
// consistent snapshot (S543): the live file the tree restore puts back may
// be torn or depend on a WAL, so after the trees are restored the snapshot
// replaces it and the journal, WAL and shared-memory files beside it go.
type PlannedSnapshot struct {
	BackupPath string
	Encrypted  bool
	// TreeTarget is the restored tree holding the database; Path is the
	// database file relative to it.
	TreeTarget string
	Path       string
}

// Target is where the database file is restored.
func (s PlannedSnapshot) Target() string {
	return filepath.Join(s.TreeTarget, filepath.FromSlash(s.Path))
}

var journalSuffixes = []string{"-wal", "-shm", "-journal"}

func validateDatabaseRecord(m Manifest, rec *DatabaseRecord) error {
	clean := path.Clean(rec.Path)
	if rec.Path == "" || path.IsAbs(rec.Path) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("backup: run records an invalid database path %q", rec.Path)
	}
	known := map[string]bool{}
	for _, e := range m.Entries {
		known[e] = true
	}
	if !known[rec.Entry] || !known[rec.Tree] || rec.Entry == rec.Tree {
		return fmt.Errorf("backup: run records a database snapshot that is not one of its entries")
	}
	return nil
}

func planSnapshot(plan *RestorePlan, run Run, rec *DatabaseRecord, targets map[string]string) error {
	treeTarget := targets[rec.Tree]
	if treeTarget == "" {
		return fmt.Errorf("backup: database snapshot %q has no restored tree to go into", rec.Entry)
	}
	snap := &PlannedSnapshot{BackupPath: filepath.Join(run.Dir, rec.Entry), TreeTarget: treeTarget, Path: path.Clean(rec.Path)}
	if archive, ok := run.Manifest.Archives[rec.Entry]; ok && run.Manifest.Encrypted {
		if archive == "" || filepath.IsAbs(archive) || strings.Contains(archive, "..") {
			return fmt.Errorf("backup: entry %q names an invalid archive", rec.Entry)
		}
		snap.BackupPath, snap.Encrypted = filepath.Join(run.Dir, archive), true
	}
	plan.Snapshot = snap
	plan.Notes = append(plan.Notes, fmt.Sprintf("the database %s is restored from its consistent snapshot, replacing the copied live file; its journal and WAL files are removed", snap.Target()))
	plan.Warnings = append(plan.Warnings, fmt.Sprintf("stop %s before restoring database entry %q", run.Package, rec.Path))
	return nil
}

// restoreSnapshot writes the snapshot over the restored database file with
// that file's mode and owner, then removes the files the live database left
// beside it. A bad snapshot fails before anything is replaced.
func restoreSnapshot(s PlannedSnapshot, identities []age.Identity) error {
	target := s.Target()
	if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("backup: refusing to restore a database over symlink %q", target)
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, "."+filepath.Base(target)+".snapshot-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	staged := filepath.Join(tmp, "db")
	if s.Encrypted || isEncryptedFile(s.BackupPath) {
		r, closeFn, err := openDecrypted(s.BackupPath, identities)
		if err != nil {
			return err
		}
		defer closeFn()
		if err := extractFile(r, staged); err != nil {
			return err
		}
	} else if err := copySnapshotFile(s.BackupPath, staged); err != nil {
		return err
	}
	if err := checkSQLite(staged); err != nil {
		return fmt.Errorf("backup: snapshot of %q: %w", target, err)
	}
	mode, uid, gid, owned := os.FileMode(0o600), 0, 0, false
	if info, err := os.Lstat(target); err == nil {
		mode = info.Mode().Perm()
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			uid, gid, owned = int(st.Uid), int(st.Gid), true
		}
	}
	if err := os.Chmod(staged, mode); err != nil {
		return err
	}
	if owned && os.Geteuid() == 0 {
		if err := os.Lchown(staged, uid, gid); err != nil {
			return fmt.Errorf("backup: chown %q: %w", target, err)
		}
	}
	for _, suffix := range journalSuffixes {
		if err := os.Remove(target + suffix); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := os.Rename(staged, target); err != nil {
		return fmt.Errorf("backup: install snapshot %q: %w", target, err)
	}
	return nil
}

func copySnapshotFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func checkSQLite(file string) error {
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("integrity check: %s", result)
	}
	return nil
}
