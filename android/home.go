// This file owns the ~/.appkit home layout: the managed Android SDK/NDK and
// the persistent per-project Gradle scaffolds.
//
// ~/.appkit (override with APPKIT_HOME) contains:
//
//	env                  shell environment written by `appkit doctor --fix`
//	sdk/                 managed Android SDK + NDK
//	projects/<key>/      generated Gradle/Java scaffold for one project
//
// Projects therefore only carry appkit.yml, their Go sources and frontend/
// assets - never Java or Gradle files.

package android

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AppkitHome returns the appkit home directory: $APPKIT_HOME when set,
// otherwise ~/.appkit.
func AppkitHome() (string, error) {
	if h := strings.TrimSpace(os.Getenv("APPKIT_HOME")); h != "" {
		return filepath.Abs(h)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home directory: %w", err)
	}
	return filepath.Join(home, ".appkit"), nil
}

// ManagedSDKDir returns the Android SDK directory managed by appkit
// (~/.appkit/sdk).
func ManagedSDKDir() (string, error) {
	home, err := AppkitHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "sdk"), nil
}

// ProjectsDir returns the directory that holds the per-project Gradle
// scaffolds (~/.appkit/projects).
func ProjectsDir() (string, error) {
	home, err := AppkitHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "projects"), nil
}

// ProjectScaffoldDir returns the persistent Gradle/Java scaffold directory
// for a project, under ~/.appkit/projects. The directory name is derived from
// the canonical absolute project root so it stays stable across builds and
// distinct for separate projects (even with the same base name).
func ProjectScaffoldDir(rootDir string) (string, error) {
	projects, err := ProjectsDir()
	if err != nil {
		return "", err
	}
	key, err := projectScaffoldKey(rootDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(projects, key), nil
}

func projectScaffoldKey(rootDir string) (string, error) {
	abs, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	// Resolve symlinks when possible so a project reached through a symlinked
	// path reuses the same scaffold.
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	sum := sha256.Sum256([]byte(abs))
	hash := hex.EncodeToString(sum[:])[:12]
	return sanitizeProjectName(filepath.Base(abs)) + "-" + hash, nil
}

func sanitizeProjectName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
			lastDash = false
		default:
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "project"
	}
	return out
}
