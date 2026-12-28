//go:build !android

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	android "github.com/malivvan/appkit/android"
)

func finalPackCfg() *android.Config {
	cfg := android.Default()
	cfg.Name = "Pack Final"
	cfg.AppID = "com.example.packfinal"
	cfg.Version = "1.2.3"
	cfg.Go.Dir = "."
	cfg.Package = android.PackageConfig{
		Name:        "pack-final",
		Binary:      "pack-final",
		Backend:     "gtk4",
		Desktop:     true,
		Maintainer:  "Test <t@example.com>",
		Description: "final pack fixture",
	}
	return cfg
}

func finalFakeGo(t *testing.T, fail bool) {
	t.Helper()
	dir := t.TempDir()
	body := "#!/bin/sh\n" +
		"out=\"\"\n" +
		"while [ \"$#\" -gt 0 ]; do\n" +
		"  if [ \"$1\" = \"-o\" ]; then shift; out=\"$1\"; fi\n" +
		"  shift\n" +
		"done\n"
	if fail {
		body += "exit 1\n"
	} else {
		body += "if [ -n \"$out\" ]; then mkdir -p \"$(dirname \"$out\")\"; printf not-a-binary > \"$out\"; fi\nexit 0\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
}

func finalPNG(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	img.SetNRGBA(0, 0, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func finalWriteFile(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFinalPackLinuxValidationAndErrors(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	base := finalPackCfg()
	opts := linuxPackOptions{cfg: base, rootDir: root, formats: []string{"deb"}, backend: "gtk4", archs: []string{"amd64"}, outputDir: out}

	cases := []struct {
		name string
		mod  func(o *linuxPackOptions)
	}{
		{"bad name", func(o *linuxPackOptions) { o.cfg.Package.Name = "bad/name" }},
		{"bad binary", func(o *linuxPackOptions) { o.cfg.Package.Binary = "bad/name" }},
		{"empty display", func(o *linuxPackOptions) { o.cfg.Name = "" }},
		{"empty version", func(o *linuxPackOptions) { o.cfg.Version = "" }},
		{"bad backend", func(o *linuxPackOptions) { o.backend = "bogus" }},
		{"no archs", func(o *linuxPackOptions) { o.archs = nil }},
		{"bad arch", func(o *linuxPackOptions) { o.archs = []string{"mips"} }},
		{"no formats", func(o *linuxPackOptions) { o.formats = nil }},
		{"bad output dir", func(o *linuxPackOptions) {
			file := finalWriteFile(t, filepath.Join(t.TempDir(), "file"), []byte("x"))
			o.outputDir = filepath.Join(file, "sub")
		}},
		{"bad icon path", func(o *linuxPackOptions) { o.cfg.Package.Icon = "missing.png" }},
	}
	for _, tc := range cases {
		o := opts
		cfgCopy := *base
		o.cfg = &cfgCopy
		tc.mod(&o)
		if _, err := packLinux(o); err == nil {
			t.Errorf("%s: packLinux should fail", tc.name)
		}
	}

	// Truncated PNG passes DecodeConfig but fails scaling.
	cfg := *base
	cfg.Package.Icon = finalWriteFile(t, filepath.Join(root, "trunc.png"), finalPNG(t, 8)[:33])
	o := opts
	o.cfg = &cfg
	if _, err := packLinux(o); err == nil {
		t.Fatal("packLinux truncated icon should fail")
	}

	// TMPDIR error path.
	file := finalWriteFile(t, filepath.Join(root, "tmpfile"), []byte("x"))
	t.Setenv("TMPDIR", filepath.Join(file, "missing"))
	o2 := opts
	cfg2 := *base
	o2.cfg = &cfg2
	if _, err := packLinux(o2); err == nil {
		t.Fatal("packLinux with bad TMPDIR should fail")
	}
	t.Setenv("TMPDIR", "")

	// Go build failure.
	finalFakeGo(t, true)
	o3 := opts
	cfg3 := *base
	o3.cfg = &cfg3
	if _, err := packLinux(o3); err == nil {
		t.Fatal("packLinux with failing go should fail")
	}

	// nfpm unknown format and validation error.
	finalFakeGo(t, false)
	o4 := opts
	cfg4 := *base
	o4.cfg = &cfg4
	o4.formats = []string{"bogus"}
	if _, err := packLinux(o4); err == nil {
		t.Fatal("packLinux unknown format should fail")
	}

	// Successful packaging + unwritable output dir for Create.
	o6 := opts
	cfg6 := *base
	o6.cfg = &cfg6
	o6.outputDir = filepath.Join(t.TempDir(), "ok")
	if produced, err := packLinux(o6); err != nil || len(produced) == 0 {
		t.Fatalf("packLinux success = %v, %v", produced, err)
	}
	roDir := filepath.Join(t.TempDir(), "ro")
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })
	o7 := opts
	cfg7 := *base
	o7.cfg = &cfg7
	o7.outputDir = roDir
	if _, err := packLinux(o7); err == nil {
		t.Fatal("packLinux read-only output should fail")
	}

	// Helper branches.
	if got := runtimeDependencies("ipk", "gtk4"); got != nil {
		t.Fatalf("ipk deps = %v", got)
	}
	if _, err := loadPackIcon(&android.Config{Package: android.PackageConfig{Icon: finalWriteFile(t, filepath.Join(root, "bad.png"), []byte("not png"))}}, root); err == nil {
		t.Fatal("loadPackIcon invalid png should fail")
	}
	if _, err := prepareLinuxIcons(finalPNG(t, 8), "x", file); err == nil {
		t.Fatal("prepareLinuxIcons file tmpDir should fail")
	}
	if _, err := prepareLinuxIcons([]byte("bad"), "x", t.TempDir()); err == nil {
		t.Fatal("prepareLinuxIcons bad icon should fail")
	}
	iconDir := filepath.Join(t.TempDir(), "icons")
	if err := os.MkdirAll(filepath.Join(iconDir, "16.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareLinuxIcons(finalPNG(t, 8), "x", filepath.Dir(iconDir)); err == nil {
		t.Fatal("prepareLinuxIcons directory destination should fail")
	}

	// buildDesktopBinary with empty Go.Dir and failing go.
	finalFakeGo(t, false)
	cfg8 := *base
	cfg8.Go.Dir = ""
	if err := buildDesktopBinary(&cfg8, root, "linux", "amd64", filepath.Join(out, "bin"), ""); err != nil {
		t.Fatalf("buildDesktopBinary: %v", err)
	}
	finalFakeGo(t, true)
	if err := buildDesktopBinary(&cfg8, root, "linux", "amd64", filepath.Join(out, "bin2"), ""); err == nil {
		t.Fatal("buildDesktopBinary failing go should fail")
	}
}

func TestFinalPackMacOSAndMSIValidation(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	base := finalPackCfg()

	// packDarwin validation branches.
	dopts := darwinPackOptions{cfg: base, rootDir: root, outputDir: out}
	for _, mod := range []func(*darwinPackOptions){
		func(o *darwinPackOptions) { o.cfg.Package.Name = "bad/name" },
		func(o *darwinPackOptions) { o.cfg.Package.Binary = "bad/name" },
		func(o *darwinPackOptions) { o.cfg.Name = ""; o.cfg.Version = "" },
		func(o *darwinPackOptions) { o.cfg.Version = "" },
		func(o *darwinPackOptions) { o.cfg.Package.Icon = "missing.png" },
	} {
		cfg := *base
		o := dopts
		o.cfg = &cfg
		mod(&o)
		if _, err := packDarwin(o); err == nil {
			t.Fatal("packDarwin invalid config should fail")
		}
	}
	// bad output dir
	file := finalWriteFile(t, filepath.Join(root, "file"), []byte("x"))
	cfgBadOut := *base
	o := dopts
	o.cfg = &cfgBadOut
	o.outputDir = filepath.Join(file, "sub")
	if _, err := packDarwin(o); err == nil {
		t.Fatal("packDarwin bad output dir should fail")
	}
	// bad TMPDIR
	t.Setenv("TMPDIR", filepath.Join(file, "missing"))
	cfgTmp := *base
	o2 := dopts
	o2.cfg = &cfgTmp
	if _, err := packDarwin(o2); err == nil {
		t.Fatal("packDarwin bad TMPDIR should fail")
	}
	t.Setenv("TMPDIR", "")
	// build failure
	finalFakeGo(t, true)
	cfgGo := *base
	o3 := dopts
	o3.cfg = &cfgGo
	if _, err := packDarwin(o3); err == nil {
		t.Fatal("packDarwin failing go should fail")
	}
	// non-Mach-O built outputs fail universal combine
	finalFakeGo(t, false)
	o4 := dopts
	cfg4 := *base
	o4.cfg = &cfg4
	if _, err := packDarwin(o4); err == nil {
		t.Fatal("packDarwin non-Mach-O should fail")
	}

	// createUniversalMachO branches.
	if err := createUniversalMachO(filepath.Join(out, "uni"), nil); err == nil {
		t.Fatal("createUniversalMachO empty should fail")
	}
	if err := createUniversalMachO(filepath.Join(out, "uni"), []string{filepath.Join(root, "missing")}); err == nil {
		t.Fatal("createUniversalMachO missing slice should fail")
	}

	// writeMacAppBundle branches.
	uni := finalWriteFile(t, filepath.Join(root, "uni"), []byte("exe"))
	if err := writeMacAppBundle(filepath.Join(root, "app1"), "Name", "Desc", "bin", "", "1.0", uni, nil); err != nil {
		t.Fatalf("writeMacAppBundle fallback bundleID: %v", err)
	}
	appFile := finalWriteFile(t, filepath.Join(root, "appfile"), []byte("x"))
	if err := writeMacAppBundle(appFile, "Name", "Desc", "bin", "id", "1.0", uni, nil); err == nil {
		t.Fatal("writeMacAppBundle file app dir should fail")
	}
	if err := writeMacAppBundle(filepath.Join(root, "app2"), "Name", "Desc", "bin", "id", "1.0", filepath.Join(root, "missing"), nil); err == nil {
		t.Fatal("writeMacAppBundle missing exe should fail")
	}
	if err := writeMacAppBundle(filepath.Join(root, "app3"), "Name", "Desc", "bin", "id", "1.0", uni, []byte("bad")); err == nil {
		t.Fatal("writeMacAppBundle bad icon should fail")
	}
	if _, err := encodeICNS([]byte("bad")); err == nil {
		t.Fatal("encodeICNS bad png should fail")
	}

	// packWindows validation branches.
	wopts := windowsPackOptions{cfg: base, rootDir: root, archs: []string{"amd64"}, outputDir: out}
	for _, mod := range []func(*windowsPackOptions){
		func(o *windowsPackOptions) { o.cfg.Package.Name = "bad/name" },
		func(o *windowsPackOptions) { o.cfg.Package.Binary = "bad/name" },
		func(o *windowsPackOptions) { o.cfg.Name = ""; o.cfg.Package.Maintainer = "<x@y>" },
		func(o *windowsPackOptions) { o.cfg.Version = "" },
		func(o *windowsPackOptions) { o.archs = []string{"mips"} },
		func(o *windowsPackOptions) { o.cfg.Package.Icon = "missing.png" },
	} {
		cfg := *base
		o := wopts
		o.cfg = &cfg
		mod(&o)
		if _, err := packWindows(o); err == nil {
			t.Fatal("packWindows invalid config should fail")
		}
	}
	cfgOut := *base
	oW := wopts
	oW.cfg = &cfgOut
	oW.outputDir = filepath.Join(file, "sub")
	if _, err := packWindows(oW); err == nil {
		t.Fatal("packWindows bad output dir should fail")
	}
	// Truncated icon: DecodeConfig succeeds, Decode fails.
	cfgTrunc := *base
	cfgTrunc.Package.Icon = finalWriteFile(t, filepath.Join(root, "trunc.png"), finalPNG(t, 8)[:33])
	oT := wopts
	oT.cfg = &cfgTrunc
	if _, err := packWindows(oT); err == nil {
		t.Fatal("packWindows truncated icon should fail")
	}
	// TMPDIR error
	t.Setenv("TMPDIR", filepath.Join(file, "missing"))
	oTmp := wopts
	cfgTmp2 := *base
	oTmp.cfg = &cfgTmp2
	if _, err := packWindows(oTmp); err == nil {
		t.Fatal("packWindows bad TMPDIR should fail")
	}
	t.Setenv("TMPDIR", "")
	// failing go
	finalFakeGo(t, true)
	oWF := wopts
	cfgFailGo := *base
	oWF.cfg = &cfgFailGo
	if _, err := packWindows(oWF); err == nil {
		t.Fatal("packWindows failing go should fail")
	}
	// non-PE executable resource embed failure
	finalFakeGo(t, false)
	oWR := wopts
	cfgRes := *base
	oWR.cfg = &cfgRes
	if _, err := packWindows(oWR); err == nil {
		t.Fatal("packWindows non-PE should fail")
	}

	// applyWindowsResources error branches.
	zero := image.NewNRGBA(image.Rect(0, 0, 0, 0))
	if err := applyWindowsResources(filepath.Join(root, "missing.exe"), zero, "P", "D", "C", "f.exe", "1.0"); err == nil {
		t.Fatal("applyWindowsResources zero image should fail")
	}
	if err := applyWindowsResources(filepath.Join(root, "missing.exe"), image.NewNRGBA(image.Rect(0, 0, 8, 8)), "P", "", "", "f.exe", "1.0"); err == nil {
		t.Fatal("applyWindowsResources missing exe should fail")
	}
}
