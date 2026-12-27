package android

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigLoadSaveAndPermissionHelpers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "appkit.yml")
	cfg := Default()
	cfg.Name = "Coverage App"
	cfg.Permissions = []string{"internet"}
	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("Save did not create %s: %v", path, err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Name != "Coverage App" {
		t.Fatalf("loaded name = %q, want %q", loaded.Name, "Coverage App")
	}
	if _, err := Load(filepath.Join(dir, "missing.yml")); err == nil {
		t.Fatal("Load of a missing file must return an error")
	}

	if err := cfg.EnablePermission("camera"); err != nil {
		t.Fatalf("EnablePermission: %v", err)
	}
	if !permissionKeyEnabled(cfg, "camera") {
		t.Fatal("EnablePermission did not add camera")
	}
	if err := cfg.EnablePermission("camera"); err != nil {
		t.Fatalf("EnablePermission twice: %v", err)
	}
	if err := cfg.EnablePermission("not_a_permission"); err == nil {
		t.Fatal("EnablePermission with an unknown key must error")
	}
	cfg.DisablePermission("camera")
	if permissionKeyEnabled(cfg, "camera") {
		t.Fatal("DisablePermission did not remove camera")
	}
	if k := cfg.KebabName(); strings.TrimSpace(k) == "" {
		t.Fatal("KebabName returned empty")
	}
}

func TestConfigScalarHelpers(t *testing.T) {
	intCases := []struct {
		in   any
		want int
		ok   bool
	}{
		{7, 7, true},
		{" 42 ", 42, true},
		{"nope", 0, false},
		{3.5, 0, false},
		{nil, 0, false},
	}
	for _, c := range intCases {
		got, ok := asInt(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("asInt(%#v) = (%d,%v), want (%d,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
	boolCases := []struct {
		in   any
		want bool
	}{
		{true, true},
		{false, false},
		{"yes", true},
		{" TRUE ", true},
		{"1", true},
		{"no", false},
		{42, false},
		{nil, false},
	}
	for _, c := range boolCases {
		if got := asBool(c.in); got != c.want {
			t.Errorf("asBool(%#v) = %v, want %v", c.in, got, c.want)
		}
	}
}
