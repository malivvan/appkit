//go:build !android

package main

import (
	"os"
	"path/filepath"
	"testing"

	android "github.com/malivvan/appkit/android"
)

func TestInitAndPermissionsFlow(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := cmdInit([]string{"--name", "Demo App", "--app-id", "com.example.demo", "--scaffold"}); err != nil {
		t.Fatalf("init: %v", err)
	}
	for _, f := range []string{"appkit.yml", "main.go", filepath.Join("frontend", "index.html")} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	cfg, err := android.Load("appkit.yml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppID != "com.example.demo" || cfg.Name != "Demo App" {
		t.Errorf("config not applied: %+v", cfg)
	}

	if err := cmdPerm([]string{"add", "--preset", "remote_control"}); err != nil {
		t.Fatalf("add preset: %v", err)
	}
	if err := cmdPerm([]string{"add", "camera"}); err != nil {
		t.Fatalf("add camera: %v", err)
	}
	if err := cmdPerm([]string{"remove", "camera"}); err != nil {
		t.Fatalf("remove camera: %v", err)
	}
	cfg, _ = android.Load("appkit.yml")
	if !containsString(cfg.Permissions, "accessibility") {
		t.Error("remote_control preset not applied")
	}
	if containsString(cfg.Permissions, "camera") {
		t.Error("camera should have been removed")
	}
	if err := cmdPerm([]string{"add"}); err == nil {
		t.Error("expected error for add with no keys")
	}
	if err := cmdPerm([]string{"remove", "bogus"}); err == nil {
		t.Error("expected error for unknown permission")
	}
	if err := cmdPerm([]string{"nope"}); err == nil {
		t.Error("expected error for unknown subcommand")
	}
}

func TestInitRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("appkit.yml", []byte("app_id: com.example.x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdInit(nil); err == nil {
		t.Error("expected error overwriting existing appkit.yml")
	}
	if err := cmdInit([]string{"--force", "--app-id", "com.example.y"}); err != nil {
		t.Errorf("--force init: %v", err)
	}
}

func TestHelpers(t *testing.T) {
	if got := splitList("arm64-v8a, x86_64 ,"); len(got) != 2 || got[1] != "x86_64" {
		t.Errorf("splitList = %v", got)
	}
	if got := mergeUnique([]string{"a", "b"}, []string{"b", "c"}); len(got) != 3 || got[2] != "c" {
		t.Errorf("mergeUnique = %v", got)
	}
}

func TestWatchFingerprintDetectsChange(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "main.go")
	if err := os.WriteFile(f, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := watchFingerprint(dir)
	if second := watchFingerprint(dir); first != second {
		t.Fatalf("fingerprint unstable: %d != %d", first, second)
	}
	if err := os.WriteFile(f, []byte("package main\n// changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed := watchFingerprint(dir); changed == first {
		t.Error("fingerprint did not change after edit")
	}
}
