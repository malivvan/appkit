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
