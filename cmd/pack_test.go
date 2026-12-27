//go:build !android

package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tc-hib/winres"

	"github.com/malivvan/appkit"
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

func writeFixtureModule(t *testing.T, root string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module packfixture\n\ngo 1.27.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fixtureConfig() *android.Config {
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
	return cfg
}

func testIconPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 4), G: uint8(y * 4), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLoadPackIcon(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig()

	// No icon configured: falls back to appkit's built-in icon.
	got, err := loadPackIcon(cfg, root)
	if err != nil {
		t.Fatalf("default icon: %v", err)
	}
	if !bytes.Equal(got, appkit.EmbeddedIcon()) {
		t.Error("default icon is not appkit.EmbeddedIcon()")
	}

	// Configured icon is read relative to the repository root.
	icon := testIconPNG(t)
	if err := os.WriteFile(filepath.Join(root, "icon.png"), icon, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.Package.Icon = "icon.png"
	got, err = loadPackIcon(cfg, root)
	if err != nil {
		t.Fatalf("custom icon: %v", err)
	}
	if !bytes.Equal(got, icon) {
		t.Error("custom icon bytes mismatch")
	}

	// Missing and invalid icons fail loudly.
	cfg.Package.Icon = "missing.png"
	if _, err := loadPackIcon(cfg, root); err == nil {
		t.Error("expected error for missing icon")
	}
	if err := os.WriteFile(filepath.Join(root, "bad.png"), []byte("not a png"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.Package.Icon = "bad.png"
	if _, err := loadPackIcon(cfg, root); err == nil {
		t.Error("expected error for invalid icon")
	}
}

func TestApplyWindowsResources(t *testing.T) {
	root := t.TempDir()
	writeFixtureModule(t, root)
	cfg := fixtureConfig()
	exe := filepath.Join(root, "out.exe")
	if err := buildDesktopBinary(cfg, root, "windows", "amd64", exe, "-s -w -H windowsgui"); err != nil {
		t.Fatalf("build windows exe: %v", err)
	}
	icon, err := png.Decode(bytes.NewReader(testIconPNG(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err := applyWindowsResources(exe, icon, "Pack Fixture", "fixture app", "Test", "pack-fixture.exe", "1.2.3"); err != nil {
		t.Fatalf("applyWindowsResources: %v", err)
	}
	f, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	rs, err := winres.LoadFromEXE(f)
	if err != nil {
		t.Fatalf("LoadFromEXE after patching: %v", err)
	}
	if rs.Count() == 0 {
		t.Error("patched exe has no resources")
	}
}

func TestPackWindowsMSI(t *testing.T) {
	root := t.TempDir()
	writeFixtureModule(t, root)
	cfg := fixtureConfig()
	out := filepath.Join(root, "out")
	pkgs, err := packWindows(windowsPackOptions{
		cfg:       cfg,
		rootDir:   root,
		archs:     []string{"amd64"},
		outputDir: out,
	})
	if err != nil {
		t.Fatalf("packWindows: %v", err)
	}
	if len(pkgs) != 1 || !strings.HasSuffix(pkgs[0], ".msi") {
		t.Fatalf("packages = %v, want one .msi", pkgs)
	}
	data, err := os.ReadFile(pkgs[0])
	if err != nil {
		t.Fatal(err)
	}
	oleMagic := []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}
	if !bytes.HasPrefix(data, oleMagic) {
		t.Errorf("msi has wrong magic: % x", data[:8])
	}

	// Unsupported architecture fails clearly.
	if _, err := packWindows(windowsPackOptions{
		cfg: cfg, rootDir: root, archs: []string{"riscv64"}, outputDir: out,
	}); err == nil {
		t.Error("expected error for unsupported Windows architecture")
	}
}

func TestPackDarwinUniversal(t *testing.T) {
	root := t.TempDir()
	writeFixtureModule(t, root)
	cfg := fixtureConfig()
	out := filepath.Join(root, "out")
	pkgs, err := packDarwin(darwinPackOptions{
		cfg:       cfg,
		rootDir:   root,
		outputDir: out,
	})
	if err != nil {
		t.Fatalf("packDarwin: %v", err)
	}
	if len(pkgs) != 2 {
		t.Fatalf("packages = %v, want universal exe + .app bundle", pkgs)
	}

	var uniPath, appDir string
	for _, p := range pkgs {
		if strings.HasSuffix(p, "_darwin_universal") {
			uniPath = p
		}
		if strings.HasSuffix(p, ".app") {
			appDir = p
		}
	}
	if uniPath == "" || appDir == "" {
		t.Fatalf("unexpected packages: %v", pkgs)
	}

	data, err := os.ReadFile(uniPath)
	if err != nil {
		t.Fatal(err)
	}
	fat, err := macho.NewFatFile(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("universal binary is not a fat Mach-O: %v", err)
	}
	if len(fat.Arches) != 2 {
		t.Fatalf("universal binary has %d arches, want 2", len(fat.Arches))
	}
	got := map[macho.Cpu]bool{}
	for _, a := range fat.Arches {
		got[a.Cpu] = true
	}
	if !got[macho.CpuAmd64] || !got[macho.CpuArm64] {
		t.Errorf("universal binary arches = %v, want amd64+arm64", got)
	}
	_ = fat.Close()

	// .app bundle structure and icon/plist contents.
	exe := filepath.Join(appDir, "Contents", "MacOS", "pack-fixture")
	exeData, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("bundle executable missing: %v", err)
	}
	if !bytes.Equal(exeData, data) {
		t.Error("bundle executable differs from universal binary")
	}
	icns, err := os.ReadFile(filepath.Join(appDir, "Contents", "Resources", "pack-fixture.icns"))
	if err != nil {
		t.Fatalf("bundle icon missing: %v", err)
	}
	if !bytes.HasPrefix(icns, []byte("icns")) {
		t.Error("icns icon has wrong magic")
	}
	total := binary.BigEndian.Uint32(icns[4:8])
	if int(total) != len(icns) {
		t.Errorf("icns length field = %d, file is %d", total, len(icns))
	}
	plist, err := os.ReadFile(filepath.Join(appDir, "Contents", "Info.plist"))
	if err != nil {
		t.Fatalf("Info.plist missing: %v", err)
	}
	ps := string(plist)
	for _, want := range []string{
		"<key>CFBundleIdentifier</key>",
		"<string>com.example.myapp</string>",
		"<key>CFBundleExecutable</key>",
		"<string>pack-fixture</string>",
		"<key>CFBundleIconFile</key>",
		"<string>pack-fixture</string>",
	} {
		if !strings.Contains(ps, want) {
			t.Errorf("Info.plist missing %q:\n%s", want, ps)
		}
	}
}

func TestEncodeICNS(t *testing.T) {
	data, err := encodeICNS(testIconPNG(t))
	if err != nil {
		t.Fatalf("encodeICNS: %v", err)
	}
	if !bytes.HasPrefix(data, []byte("icns")) {
		t.Fatal("missing icns magic")
	}
	if int(binary.BigEndian.Uint32(data[4:8])) != len(data) {
		t.Error("icns total length mismatch")
	}
	seen := map[string]bool{}
	off := 8
	for off < len(data) {
		if off+8 > len(data) {
			t.Fatalf("truncated chunk header at %d", off)
		}
		typ := string(data[off : off+4])
		n := int(binary.BigEndian.Uint32(data[off+4 : off+8]))
		if n < 8 || off+n > len(data) {
			t.Fatalf("bad chunk %q length %d at %d", typ, n, off)
		}
		if !bytes.HasPrefix(data[off+8:off+n], []byte{0x89, 'P', 'N', 'G'}) {
			t.Errorf("chunk %q payload is not PNG", typ)
		}
		seen[typ] = true
		off += n
	}
	if off != len(data) {
		t.Errorf("chunks end at %d, want %d", off, len(data))
	}
	for _, want := range []string{"ic07", "ic08", "ic09", "ic10", "ic11", "ic12", "ic13", "ic14"} {
		if !seen[want] {
			t.Errorf("icns missing chunk %q", want)
		}
	}
}
