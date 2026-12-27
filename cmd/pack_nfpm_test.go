//go:build !android

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	android "github.com/malivvan/appkit/android"
)

func TestRuntimeDependencies(t *testing.T) {
	cases := []struct {
		format, backend string
		want            []string
	}{
		{"deb", "gtk3", []string{"libgtk-3-0t64 | libgtk-3-0", "libwebkit2gtk-4.1-0 | libwebkit2gtk-4.0-37"}},
		{"deb", "gtk4", []string{"libgtk-4-1", "libwebkitgtk-6.0-4"}},
		{"rpm", "gtk3", []string{"gtk3", "webkit2gtk4.1"}},
		{"rpm", "gtk4", []string{"gtk4", "webkitgtk6.0"}},
		{"apk", "gtk3", []string{"gtk+3.0", "webkit2gtk-4.1"}},
		{"apk", "gtk4", []string{"gtk4.0", "webkit2gtk-6.0"}},
		{"arch", "gtk3", []string{"gtk3", "webkit2gtk-4.1"}},
		{"arch", "gtk4", []string{"gtk4", "webkitgtk-6.0"}},
		{"ipk", "gtk3", nil},
		{"ipk", "gtk4", nil},
	}
	for _, tc := range cases {
		got := runtimeDependencies(tc.format, tc.backend)
		if len(got) != len(tc.want) {
			t.Errorf("%s/%s: got %v, want %v", tc.format, tc.backend, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s/%s: dep %d = %q, want %q", tc.format, tc.backend, i, got[i], tc.want[i])
			}
		}
	}
}

func TestParsePackFormats(t *testing.T) {
	cfg := android.Default()
	got, err := parsePackFormats("", cfg)
	if err != nil || len(got) != 1 || got[0] != "android" {
		t.Errorf("default formats = %v, %v; want [android]", got, err)
	}
	got, err = parsePackFormats("linux", cfg)
	if err != nil || len(got) != len(linuxFormats) {
		t.Errorf("linux formats = %v, %v", got, err)
	}
	got, err = parsePackFormats("all", cfg)
	if err != nil || len(got) != len(linuxFormats)+3 || got[0] != "android" {
		t.Errorf("all formats = %v, %v", got, err)
	}
	if !containsString(got, "msi") || !containsString(got, "darwin") {
		t.Errorf("all formats missing msi/darwin: %v", got)
	}
	got, err = parsePackFormats("msi,macos,windows", cfg)
	if err != nil || len(got) != 2 || got[0] != "msi" || got[1] != "darwin" {
		t.Errorf("windows/macos aliases = %v, %v; want [msi darwin]", got, err)
	}
	got, err = parsePackFormats("deb,archlinux,pacman,DEB", cfg)
	if err != nil || len(got) != 2 || got[0] != "deb" || got[1] != "arch" {
		t.Errorf("aliases = %v, %v; want [deb arch]", got, err)
	}
	cfg.Package.Formats = []string{"rpm", "apk"}
	got, err = parsePackFormats("", cfg)
	if err != nil || len(got) != 2 || got[0] != "rpm" || got[1] != "apk" {
		t.Errorf("config formats = %v, %v; want [rpm apk]", got, err)
	}
	cfg.Package.Formats = []string{"android", "deb"}
	got, err = parsePackFormats("", cfg)
	if err != nil || len(got) != 2 || got[0] != "android" || got[1] != "deb" {
		t.Errorf("config formats with android = %v, %v; want [android deb]", got, err)
	}
	if _, err := parsePackFormats("bogus", cfg); err == nil {
		t.Error("expected error for unknown format")
	}
}

func TestFindConfigPathWalksUp(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "appkit.yml"), []byte("name: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "cmd")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	got, err := findConfigPath("")
	if err != nil {
		t.Fatalf("findConfigPath: %v", err)
	}
	if want := filepath.Join(root, "appkit.yml"); got != want {
		t.Errorf("findConfigPath = %q, want %q", got, want)
	}
}

func TestPackLinuxAllFormats(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module packfixture\n\ngo 1.27.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := android.Default()
	cfg.Name = "Pack Fixture"
	cfg.Version = "1.2.3"
	cfg.Go.Dir = "."
	cfg.Package = android.PackageConfig{
		Name:        "pack-fixture",
		Maintainer:  "Test <test@example.com>",
		Description: "fixture app",
		Homepage:    "https://example.com",
		License:     "MIT",
		Binary:      "pack-fixture",
		Backend:     "gtk4",
		Desktop:     true,
	}
	out := filepath.Join(root, "out")
	pkgs, err := packLinux(linuxPackOptions{
		cfg:       cfg,
		rootDir:   root,
		formats:   linuxFormats,
		backend:   "gtk4",
		archs:     []string{"amd64"},
		outputDir: out,
	})
	if err != nil {
		t.Fatalf("packLinux: %v", err)
	}
	if len(pkgs) != len(linuxFormats) {
		t.Fatalf("produced %d packages, want %d: %v", len(pkgs), len(linuxFormats), pkgs)
	}
	wantMagic := map[string][]byte{
		".deb":         []byte("!<arch>\n"),
		".rpm":         {0xed, 0xab, 0xee, 0xdb},
		".apk":         {0x1f, 0x8b},
		".ipk":         {0x1f, 0x8b},
		".pkg.tar.zst": {0x28, 0xb5, 0x2f, 0xfd},
	}
	seen := map[string]bool{}
	for _, p := range pkgs {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) == 0 {
			t.Errorf("empty package %s", p)
		}
		matched := false
		for suffix, magic := range wantMagic {
			if strings.HasSuffix(p, suffix) && bytes.HasPrefix(data, magic) {
				seen[suffix] = true
				matched = true
			}
		}
		if !matched {
			t.Errorf("unexpected package file/magic: %s", p)
		}
	}
	for suffix := range wantMagic {
		if !seen[suffix] {
			t.Errorf("missing package with suffix %q", suffix)
		}
	}
}

func TestPackLinuxGtk3AndExtraDeps(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module packfixture\n\ngo 1.27.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := android.Default()
	cfg.Name = "Pack Fixture"
	cfg.Version = "0.9.0"
	cfg.Go.Dir = "."
	cfg.Package = android.PackageConfig{
		Name:    "pack-fixture",
		Binary:  "pack-fixture",
		Backend: "gtk3",
		Desktop: false,
		Depends: []string{"config-extra"},
	}
	out := filepath.Join(root, "out")
	pkgs, err := packLinux(linuxPackOptions{
		cfg:          cfg,
		rootDir:      root,
		formats:      []string{"arch"},
		backend:      "gtk3",
		archs:        []string{"amd64"},
		outputDir:    out,
		extraDepends: []string{"cli-extra"},
	})
	if err != nil {
		t.Fatalf("packLinux: %v", err)
	}
	if len(pkgs) != 1 || !strings.HasSuffix(pkgs[0], ".pkg.tar.zst") {
		t.Fatalf("packages = %v", pkgs)
	}
}
