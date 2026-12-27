//go:build !android

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/malivvan/appkit/android"
)

func TestPathExistsAndConfigHelpers(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "appkit.yml")
	cfg := android.Default()
	cfg.Name = "Cmd Coverage"
	if err := saveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
	if !pathExists(cfgPath) {
		t.Fatal("pathExists(cfgPath) = false")
	}
	if pathExists(filepath.Join(dir, "missing")) {
		t.Fatal("pathExists(missing) = true")
	}

	got, err := findConfigPath(cfgPath)
	if err != nil {
		t.Fatalf("findConfigPath: %v", err)
	}
	if got != cfgPath {
		t.Fatalf("findConfigPath = %q, want %q", got, cfgPath)
	}
	if _, err := findConfigPath(filepath.Join(dir, "nope.yml")); err == nil {
		t.Fatal("findConfigPath on a missing explicit path must error")
	}

	loaded, err := loadConfig(cfgPath)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if loaded.cfg.Name != "Cmd Coverage" {
		t.Fatalf("loaded name = %q, want Cmd Coverage", loaded.cfg.Name)
	}
	if loaded.root != dir {
		t.Fatalf("loaded root = %q, want %q", loaded.root, dir)
	}

	sub := filepath.Join(dir, "nested", "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	if found, err := findConfigPath(""); err != nil || found != cfgPath {
		t.Fatalf("walk-up findConfigPath = %q err=%v, want %q", found, err, cfgPath)
	}
}

func TestPrintPermissionsAndValidPackArch(t *testing.T) {
	old := enabled
	enabled = false
	defer func() { enabled = old }()

	cfg := android.Default()
	cfg.Permissions = []string{"camera", "location"}
	out := captureStdout(t, func() { printPermissions(cfg) })
	for _, want := range []string{"camera", "location", "Catalog", "Presets", "remote_control", "keepalive"} {
		if !strings.Contains(out, want) {
			t.Errorf("printPermissions output missing %q", want)
		}
	}

	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "ppc64le", "s390x", "loong64", "all"} {
		if !validPackArch(arch) {
			t.Errorf("validPackArch(%q) = false, want true", arch)
		}
	}
	for _, arch := range []string{"", "mips", "arm"} {
		if validPackArch(arch) {
			t.Errorf("validPackArch(%q) = true, want false", arch)
		}
	}
}
