package update

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// replaceBinary atomically replaces install with data and keeps the previous
// binary as install+".old" for Rollback. The temp file is written in the same
// directory so the final rename stays on one filesystem and is atomic.
func replaceBinary(install string, data []byte) error {
	if install == "" {
		return errors.New("update: empty install path")
	}
	dir := filepath.Dir(install)
	if dir == "" {
		dir = "."
	}
	mode := os.FileMode(0o755)
	if info, err := os.Stat(install); err == nil {
		mode = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(install)+".new-*")
	if err != nil {
		return fmt.Errorf("update: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	n, err := tmp.Write(data)
	if err == nil && n != len(data) {
		err = errors.New("update: short write")
	}
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("update: write new binary: %w", err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("update: chmod: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("update: sync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("update: close: %w", err)
	}

	old := install + ".old"
	hadOld := false
	if _, err := os.Stat(install); err == nil {
		_ = os.Remove(old) // replace a stale backup
		if err := os.Rename(install, old); err != nil {
			cleanup()
			return fmt.Errorf("update: move current binary aside: %w", err)
		}
		hadOld = true
	}
	if err := os.Rename(tmpName, install); err != nil {
		// Best-effort restore of the previous binary.
		if hadOld {
			_ = os.Rename(old, install)
		}
		cleanup()
		return fmt.Errorf("update: install new binary: %w", err)
	}
	return nil
}

// replaceFile atomically installs the already-downloaded file at srcPath (on the
// same filesystem as install) as install, keeping the previous binary as
// install+".old". The caller is responsible for verifying srcPath's content.
func replaceFile(install, srcPath string) error {
	if install == "" {
		return errors.New("update: empty install path")
	}
	mode := os.FileMode(0o755)
	if info, err := os.Stat(install); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.Chmod(srcPath, mode); err != nil {
		return fmt.Errorf("update: chmod new binary: %w", err)
	}
	old := install + ".old"
	hadOld := false
	if _, err := os.Stat(install); err == nil {
		_ = os.Remove(old)
		if err := os.Rename(install, old); err != nil {
			return fmt.Errorf("update: move current binary aside: %w", err)
		}
		hadOld = true
	}
	if err := os.Rename(srcPath, install); err != nil {
		if hadOld {
			_ = os.Rename(old, install)
		}
		return fmt.Errorf("update: install new binary: %w", err)
	}
	return nil
}

// rollbackBinary restores install from the install+".old" backup.
func rollbackBinary(install string) error {
	if install == "" {
		return errors.New("update: empty install path")
	}
	old := install + ".old"
	if _, err := os.Stat(old); err != nil {
		return fmt.Errorf("update: no previous version to roll back to (%s): %w", old, err)
	}
	// Unix: rename over the running binary atomically.
	if err := os.Rename(old, install); err == nil {
		return nil
	}
	// Windows: an in-use binary can be renamed but not overwritten directly.
	aside := install + ".failed"
	_ = os.Remove(aside)
	if err := os.Rename(install, aside); err != nil {
		return fmt.Errorf("update: rollback: %w", err)
	}
	if err := os.Rename(old, install); err != nil {
		_ = os.Rename(aside, install) // best-effort restore
		return fmt.Errorf("update: rollback: %w", err)
	}
	_ = os.Remove(aside)
	return nil
}
