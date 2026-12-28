package android

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFinalConfigHomeIconBranches(t *testing.T) {
	// Parse defaults when fields are explicitly emptied.
	cfg, err := Parse([]byte("go:\n  dir: \"\"\nbuild:\n  output_dir: \"\"\npackage:\n  backend: \"\"\n"))
	if err != nil {
		t.Fatalf("Parse defaults: %v", err)
	}
	if cfg.Go.Dir != "." || cfg.Build.OutputDir != "bin" || cfg.Package.Backend != "gtk4" {
		t.Fatalf("defaults = %+v", cfg)
	}
	if _, err := Parse([]byte("")); err != nil {
		t.Fatalf("Parse empty: %v", err)
	}
	// parseMap edge branches.
	if _, err := parseYAML("a:\n"); err != nil {
		t.Fatalf("parseYAML empty value: %v", err)
	}
	if _, err := parseYAML("a: 1\n  b: 2\n"); err != nil {
		t.Fatalf("parseYAML deeper indent: %v", err)
	}
	if _, err := parseYAML("- x\n"); err != nil {
		t.Fatalf("parseYAML leading list: %v", err)
	}

	// Validate min_sdk floor.
	bad := Default()
	bad.MinSDK = 10
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "min_sdk") {
		t.Fatalf("Validate min_sdk = %v", err)
	}
	// CanonicalPackageFormat apk/ipk.
	if f, ok := CanonicalPackageFormat("apk"); !ok || f != "apk" {
		t.Fatalf("apk format = %q %v", f, ok)
	}
	if f, ok := CanonicalPackageFormat("ipk"); !ok || f != "ipk" {
		t.Fatalf("ipk format = %q %v", f, ok)
	}
	// Marshal backend fallback and stable channel.
	mcfg := Default()
	mcfg.hasPackage = true
	mcfg.Package.Name = "x"
	mcfg.Package.Backend = ""
	mcfg.Update = UpdateConfig{}
	mcfg.hasUpdate = true
	out := mcfg.Marshal()
	if !strings.Contains(out, "backend: gtk4") || !strings.Contains(out, "channel: stable") {
		t.Fatalf("Marshal fallbacks = %q", out)
	}
	// Save MkdirAll error.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := mcfg.Save(filepath.Join(file, "appkit.yml")); err == nil {
		t.Fatal("Save under file should fail")
	}
	// KebabName fallback.
	emptyName := Default()
	emptyName.Name = "!!!"
	if got := emptyName.KebabName(); got != "app" {
		t.Fatalf("KebabName fallback = %q", got)
	}

	// Home error propagation.
	t.Setenv("HOME", "")
	t.Setenv("APPKIT_HOME", "")
	if _, err := AppkitHome(); err == nil {
		t.Fatal("AppkitHome without HOME should fail")
	}
	if _, err := ManagedSDKDir(); err == nil {
		t.Fatal("ManagedSDKDir without HOME should fail")
	}
	if _, err := ProjectsDir(); err == nil {
		t.Fatal("ProjectsDir without HOME should fail")
	}
	if _, err := ProjectScaffoldDir(t.TempDir()); err == nil {
		t.Fatal("ProjectScaffoldDir without HOME should fail")
	}

	// Icon helper errors.
	root := t.TempDir()
	icfg := Default()
	icfg.Package.Icon = "missing.png"
	if _, err := androidIconFiles(icfg, root); err == nil {
		t.Fatal("androidIconFiles missing icon should fail")
	}
	badIcon := filepath.Join(root, "bad.png")
	if err := os.WriteFile(badIcon, []byte("not png"), 0o644); err != nil {
		t.Fatal(err)
	}
	icfg.Package.Icon = badIcon
	if _, err := androidIconFiles(icfg, root); err == nil || !strings.Contains(err.Error(), "not a valid PNG") {
		t.Fatalf("androidIconFiles invalid png = %v", err)
	}
}

func TestFinalBuildHelperBranches(t *testing.T) {
	root := t.TempDir()
	// syncTemplateFiles MkdirAll error.
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syncTemplateFiles(filepath.Join(file, "proj"), map[string][]byte{"a": []byte("1")}); err == nil {
		t.Fatal("syncTemplateFiles under file should fail")
	}
	// writeIfChanged branches.
	dirDest := t.TempDir()
	if err := writeIfChanged(dirDest, []byte("x"), 0o644); err == nil {
		t.Fatal("writeIfChanged directory should fail")
	}
	same := filepath.Join(t.TempDir(), "same")
	if err := os.WriteFile(same, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeIfChanged(same, []byte("data"), 0o644); err != nil {
		t.Fatalf("writeIfChanged chmod: %v", err)
	}
	if err := writeIfChanged(filepath.Join(file, "sub", "x"), []byte("x"), 0o644); err == nil {
		t.Fatal("writeIfChanged parent file should fail")
	}
	// versionLess length branch and atoiSafe stop on non-digit.
	if !versionLess("1.2", "1.2.3") {
		t.Fatal("versionLess shorter should sort first")
	}
	if got := atoiSafe("12a"); got != 12 {
		t.Fatalf("atoiSafe = %d", got)
	}
	// gradleEnv empty home.
	if env := gradleEnv([]string{"A=1"}, ""); len(env) != 1 {
		t.Fatalf("gradleEnv empty = %v", env)
	}
	// copyFile dest directory error.
	src := filepath.Join(root, "src")
	if err := os.WriteFile(src, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, t.TempDir()); err == nil {
		t.Fatal("copyFile directory dest should fail")
	}

	// generate error branches.
	cfg := Default()
	cfg.Name = "Gen"
	cfg.AppID = "com.example.gen"
	cfg.Version = "1.0.0"
	cfg.Go.Dir = ""

	// HOME/APPKIT_HOME unset -> ProjectScaffoldDir failure.
	t.Setenv("HOME", "")
	t.Setenv("APPKIT_HOME", "")
	if _, err := generate(cfg, root); err == nil {
		t.Fatal("generate without HOME should fail")
	}
	// Valid home, invalid permission.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))
	badPerm := *cfg
	badPerm.Permissions = []string{"bogus"}
	if _, err := generate(&badPerm, root); err == nil {
		t.Fatal("generate invalid permission should fail")
	}
	// Invalid icon path.
	badIcon := *cfg
	badIcon.Package.Icon = "missing.png"
	if _, err := generate(&badIcon, root); err == nil {
		t.Fatal("generate missing icon should fail")
	}
	// Success with empty Go.Dir (covers default "." branch).
	proj, err := generate(cfg, root)
	if err != nil {
		t.Fatalf("generate success: %v", err)
	}
	if proj.Dir == "" {
		t.Fatal("generate returned empty proj dir")
	}

	// Clean with HOME unset returns nil after removing bin.
	cleanRoot := t.TempDir()
	t.Setenv("HOME", "")
	t.Setenv("APPKIT_HOME", "")
	if err := Clean(cleanRoot); err != nil {
		t.Fatalf("Clean no home = %v", err)
	}
}

func TestFinalToolsBuildHelpers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")

	// InstallSDK default compile SDK + ManagedSDKDir failure.
	t.Setenv("HOME", "")
	t.Setenv("APPKIT_HOME", "")
	if err := InstallSDK(0, "", false); err == nil {
		t.Fatal("InstallSDK without HOME should fail")
	}
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))

	// APPKIT_HOME points to a file -> MkdirAll sdk error.
	blocker := filepath.Join(home, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPKIT_HOME", blocker)
	if err := InstallSDK(35, "", false); err == nil {
		t.Fatal("InstallSDK under file home should fail")
	}
	// cmdline-tools path is a file.
	appHome := filepath.Join(home, ".appkit2")
	t.Setenv("APPKIT_HOME", appHome)
	if err := os.MkdirAll(filepath.Join(appHome, "sdk"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appHome, "sdk", "cmdline-tools"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InstallSDK(35, "", false); err == nil {
		t.Fatal("InstallSDK cmdline-tools file should fail")
	}
	// download failure when no tools in PATH and no sdkmanager.
	appHome2 := filepath.Join(home, ".appkit3")
	t.Setenv("APPKIT_HOME", appHome2)
	t.Setenv("PATH", t.TempDir())
	if err := InstallSDK(0, "", false); err == nil {
		t.Fatal("InstallSDK download failure should fail")
	}
	// sdkmanager exits non-zero on install.
	appHome3 := filepath.Join(home, ".appkit4")
	t.Setenv("APPKIT_HOME", appHome3)
	smDir := filepath.Join(appHome3, "sdk", "cmdline-tools", "latest", "bin")
	if err := os.MkdirAll(smDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(smDir, "sdkmanager"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := InstallSDK(35, "", true); err == nil || !strings.Contains(err.Error(), "sdkmanager install failed") {
		t.Fatalf("InstallSDK failing sdkmanager = %v", err)
	}
	// downloadFile CreateTemp error and curl failure.
	t.Setenv("TMPDIR", filepath.Join(blocker, "missing"))
	if _, err := downloadFile("https://x.invalid/a"); err == nil {
		t.Fatal("downloadFile bad TMPDIR should fail")
	}
	t.Setenv("TMPDIR", "")
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := downloadFile("https://x.invalid/a"); err == nil || !strings.Contains(err.Error(), "download") {
		t.Fatalf("downloadFile curl fail = %v", err)
	}

	// downloadCmdlineTools branches.
	if err := downloadCmdlineTools(t.TempDir()); err == nil {
		t.Fatal("downloadCmdlineTools failing download should fail")
	}
	// zip with directory entry + file, then missing cmdline-tools root.
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	if _, err := zw.Create("other/"); err != nil {
		t.Fatal(err)
	}
	w, err := zw.Create("other/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("payload"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "tools.zip")
	if err := os.WriteFile(zipPath, zbuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := exec.LookPath("cp")
	if err != nil {
		cp = "cp"
	}
	bin2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin2, "curl"), []byte("#!/bin/sh\nout=\"\"; while [ \"$#\" -gt 0 ]; do if [ \"$1\" = \"-o\" ]; then shift; out=\"$1\"; fi; shift; done; \""+cp+"\" \""+zipPath+"\" \"$out\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin2+string(os.PathListSeparator)+"/usr/bin:/bin")
	sdk := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sdk, "cmdline-tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := downloadCmdlineTools(sdk); err == nil {
		t.Fatal("downloadCmdlineTools missing root rename should fail")
	}
	// Zip with conflicting file/dir layout -> MkdirAll failure.
	var zbuf2 bytes.Buffer
	zw2 := zip.NewWriter(&zbuf2)
	w1, _ := zw2.Create("cmdline-tools/a")
	_, _ = w1.Write([]byte("x"))
	w2, _ := zw2.Create("cmdline-tools/a/b")
	_, _ = w2.Write([]byte("y"))
	_ = zw2.Close()
	zipPath2 := filepath.Join(t.TempDir(), "tools2.zip")
	if err := os.WriteFile(zipPath2, zbuf2.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin2, "curl"), []byte("#!/bin/sh\nout=\"\"; while [ \"$#\" -gt 0 ]; do if [ \"$1\" = \"-o\" ]; then shift; out=\"$1\"; fi; shift; done; \""+cp+"\" \""+zipPath2+"\" \"$out\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sdk2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sdk2, "cmdline-tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := downloadCmdlineTools(sdk2); err == nil {
		t.Fatal("downloadCmdlineTools conflicting entries should fail")
	}

	// WriteEnv error branches.
	envHome := filepath.Join(home, "envhome")
	t.Setenv("APPKIT_HOME", envHome)
	if err := os.MkdirAll(filepath.Join(envHome, "env"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteEnv("/sdk", ""); err == nil {
		t.Fatal("WriteEnv with env path directory should fail")
	}
	_ = os.RemoveAll(filepath.Join(envHome, "env"))
	// HOME unset returns early after writing env.
	t.Setenv("HOME", "")
	if err := WriteEnv("/sdk", ""); err != nil {
		t.Fatalf("WriteEnv no HOME = %v", err)
	}
	// Read-only rc file covers append open failure.
	rcHome := t.TempDir()
	t.Setenv("HOME", rcHome)
	t.Setenv("APPKIT_HOME", filepath.Join(rcHome, ".appkit"))
	rc := filepath.Join(rcHome, ".bashrc")
	if err := os.WriteFile(rc, []byte("# existing\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(rc, 0o644) })
	if err := WriteEnv("/sdk", ""); err != nil {
		t.Fatalf("WriteEnv read-only rc = %v", err)
	}

	// WriteUdev sudo failure.
	sudoBin := t.TempDir()
	if err := os.WriteFile(filepath.Join(sudoBin, "sudo"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", sudoBin)
	if err := WriteUdev(true); err == nil || !strings.Contains(err.Error(), "install udev rules") {
		t.Fatalf("WriteUdev fail = %v", err)
	}
}
