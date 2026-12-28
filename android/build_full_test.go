package android

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func fakeExec(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func setupFakeAndroidBuildEnv(t *testing.T, cfg *Config, root string) {
	t.Helper()
	home := t.TempDir()
	sdk := filepath.Join(home, "sdk")
	ndk := filepath.Join(sdk, "ndk", DefaultNDKVersion)
	toolbin := filepath.Join(ndk, "toolchains", "llvm", "prebuilt", hostTag(), "bin")
	if err := os.MkdirAll(toolbin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, abi := range cfg.ABIs {
		info, err := abiTarget(abi)
		if err != nil {
			t.Fatal(err)
		}
		cc := filepath.Join(toolbin, info.ClangPrefix+strconv.Itoa(cfg.MinSDK)+"-clang")
		if err := os.MkdirAll(filepath.Dir(cc), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cc, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(sdk, "platform-tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	fakebin := filepath.Join(home, "fakebin")
	fakeExec(t, fakebin, "go", `out=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-o" ]; then shift; out="$1"; fi
  shift
done
if [ -n "$out" ]; then mkdir -p "$(dirname "$out")"; printf fake > "$out"; fi
exit 0`)
	jdk := filepath.Join(home, "jdk")
	fakeExec(t, filepath.Join(jdk, "bin"), "java", `if [ "$FAKE_JAVA_MODE" = "fail" ]; then exit 1; fi
if [ "$FAKE_JAVA_MODE" = "noapk" ]; then exit 0; fi
mkdir -p app/build/outputs/apk/debug app/build/outputs/apk/release
printf apk > app/build/outputs/apk/debug/app-debug.apk
printf apk > app/build/outputs/apk/release/app-release.apk
exit 0`)
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))
	t.Setenv("ANDROID_HOME", sdk)
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", ndk)
	t.Setenv("JAVA_HOME", jdk)
	t.Setenv("PATH", fakebin+string(os.PathListSeparator)+"/usr/bin:/bin")
	_ = root
}

func TestBuildAssembleAndCompileSuccessWithFakeToolchain(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module fixture\n\ngo 1.27.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Default()
	cfg.Name = "Build Fixture"
	cfg.AppID = "com.example.buildfixture"
	cfg.Version = "1.0.0"
	cfg.Go.Dir = "."
	cfg.Keystore = "/tmp/keystore.jks"
	cfg.ABIs = []string{"arm64-v8a", "x86_64"}
	setupFakeAndroidBuildEnv(t, cfg, root)
	t.Setenv("APPKIT_KEYSTORE_FILE", "")

	res, err := Build(cfg, root, true)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if res == nil || res.APK == "" || len(res.ABIs) != 2 {
		t.Fatalf("Build result = %+v", res)
	}
	if _, err := os.Stat(res.APK); err != nil {
		t.Fatalf("APK missing: %v", err)
	}
	// Assemble directly (debug + missing APK + failing gradle).
	if apk, err := Assemble(cfg, root, false); err != nil || apk == "" {
		t.Fatalf("Assemble debug = %q, %v", apk, err)
	}
	if projDir, err := ProjectScaffoldDir(root); err == nil {
		_ = os.Remove(filepath.Join(projDir, "app", "build", "outputs", "apk", "debug", "app-debug.apk"))
	}
	t.Setenv("FAKE_JAVA_MODE", "noapk")
	if _, err := Assemble(cfg, root, false); err == nil || !strings.Contains(err.Error(), "did not produce") {
		t.Fatalf("Assemble no-apk error = %v", err)
	}
	t.Setenv("FAKE_JAVA_MODE", "fail")
	if _, err := Assemble(cfg, root, false); err == nil {
		t.Fatal("Assemble with failing gradle should fail")
	}
	t.Setenv("FAKE_JAVA_MODE", "")
	// Compile alone and repeat to exercise stale ABI cleanup.
	if err := Compile(cfg, root); err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if err := Compile(cfg, root); err != nil {
		t.Fatalf("Compile second: %v", err)
	}
	// Configured output dir.
	cfg.Build.OutputDir = "dist-apk"
	if apk, err := Assemble(cfg, root, true); err != nil || !strings.Contains(apk, "dist-apk") {
		t.Fatalf("Assemble custom output = %q, %v", apk, err)
	}
	if err := copyFile(filepath.Join(root, "missing"), filepath.Join(root, "dst")); err == nil {
		t.Fatal("copyFile missing source should fail")
	}
	if err := Clean(root); err != nil {
		t.Fatalf("Clean: %v", err)
	}
}

func TestConfigParseSaveAndHomeBranches(t *testing.T) {
	// Rich YAML with inline lists, quoted strings, nested sections and comments.
	yaml := `# comment
app_id: "com.example.app"
name: 'Test App'
version: 1.2.3
version_code: 7
min_sdk: 24
target_sdk: 34
compile_sdk: 35
abis:
  - arm64-v8a
  - x86_64
permissions: [camera, "location"]
go:
  tags: [android, custom]
  ldflags: "-s -w"
  dir: app
build:
  output_dir: out
keystore:
  file: release.jks
package:
  name: test-app
  formats: [deb, rpm]
  architectures: [amd64]
  desktop: false
push:
  fcm: true
update:
  public_key: abc
  repo: owner/repo
  channel: beta
  asset: "{name}_{version}"
`
	cfg, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.AppID != "com.example.app" || cfg.Name != "Test App" || cfg.VersionCode != 7 {
		t.Fatalf("parsed cfg = %+v", cfg)
	}
	if len(cfg.ABIs) != 2 || cfg.ABIs[1] != "x86_64" || len(cfg.Permissions) != 2 {
		t.Fatalf("lists = %v / %v", cfg.ABIs, cfg.Permissions)
	}
	if cfg.Go.Dir != "app" || cfg.Build.OutputDir != "out" || cfg.Keystore != "release.jks" {
		t.Fatalf("nested values = %+v", cfg)
	}
	if cfg.Package.Name != "test-app" || cfg.Package.Desktop || len(cfg.Package.Formats) != 2 {
		t.Fatalf("package = %+v", cfg.Package)
	}
	if !cfg.Push.FCM || cfg.Update.Repo != "owner/repo" || cfg.Update.Channel != "beta" {
		t.Fatalf("push/update = %+v %+v", cfg.Push, cfg.Update)
	}

	// Parse errors.
	for _, bad := range []string{"not a mapping\n", "a: [1, 2\n", "key:\n  - [unterminated\n", "root:\n  value\n"} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("Parse(%q) should fail", bad)
		}
	}
	// Save and round-trip, plus Save error.
	dir := t.TempDir()
	path := filepath.Join(dir, "appkit.yml")
	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Name != cfg.Name || !loaded.Push.FCM || loaded.Update.Asset != cfg.Update.Asset {
		t.Fatalf("round-trip mismatch: %+v", loaded)
	}
	if err := os.MkdirAll(filepath.Join(dir, "dir-target"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(filepath.Join(dir, "dir-target")); err == nil {
		t.Fatal("Save over an existing directory should fail")
	}
	if _, err := Load(filepath.Join(dir, "missing.yml")); err == nil {
		t.Fatal("Load missing file should fail")
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.yml"), []byte("not a mapping\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(dir, "bad.yml")); err == nil {
		t.Fatal("Load invalid YAML should fail")
	}

	// Home directory helpers and error paths.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", "")
	if got, err := AppkitHome(); err != nil || got != filepath.Join(home, ".appkit") {
		t.Fatalf("AppkitHome = %q, %v", got, err)
	}
	if got, err := ManagedSDKDir(); err != nil || got != filepath.Join(home, ".appkit", "sdk") {
		t.Fatalf("ManagedSDKDir = %q, %v", got, err)
	}
	if got, err := ProjectsDir(); err != nil || got != filepath.Join(home, ".appkit", "projects") {
		t.Fatalf("ProjectsDir = %q, %v", got, err)
	}
	if _, err := ProjectScaffoldDir(filepath.Join(home, "proj")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", "")
	t.Setenv("APPKIT_HOME", "")
	if _, err := AppkitHome(); err == nil {
		t.Fatal("AppkitHome with no HOME should fail")
	}

	// Config helper branches.
	if got, ok := CanonicalPackageFormat("macos"); !ok || got != "darwin" {
		t.Fatalf("CanonicalPackageFormat alias = %q, %v", got, ok)
	}
	if _, ok := CanonicalPackageFormat("unknown"); ok {
		t.Fatal("CanonicalPackageFormat unknown should fail")
	}
	if err := ValidatePackName("name", ""); err == nil {
		t.Fatal("ValidatePackName empty should fail")
	}
	if got := asString([]int{1}); got == "" {
		t.Fatal("asString fallback empty")
	}
	if got := splitInline("a, 'b,c', d"); len(got) != 3 || got[1] != " 'b,c'" {
		t.Fatalf("splitInline = %q", got)
	}
}

func TestToolchainMoreBranches(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))
	// Detect with an empty SDK and no tools in PATH covers all missing checks.
	sdk := filepath.Join(home, "empty-sdk")
	if err := os.MkdirAll(sdk, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", sdk)
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")
	t.Setenv("JAVA_HOME", "")
	t.Setenv("PATH", t.TempDir())
	r := Detect(0, "")
	if r.AllOK() {
		t.Fatal("Detect on empty toolchain should be incomplete")
	}
	checks := map[string]Status{}
	for _, c := range r.Checks {
		checks[c.Name] = c
	}
	if checks["go"].OK || checks["jdk"].OK || checks["platform"].OK || checks["build-tools"].OK || checks["ndk"].OK || checks["cmdline-tools"].OK || checks["adb"].OK {
		t.Fatalf("unexpected OK checks: %+v", r.Checks)
	}
	var st []Status
	checkDir(&st, "missing", filepath.Join(sdk, "missing"), "platforms;android-35")
	if len(st) != 1 || st[0].OK {
		t.Fatalf("checkDir missing = %+v", st)
	}
	checkDir(&st, "present", sdk, "platforms;android-35")
	if len(st) != 2 || !st[1].OK {
		t.Fatalf("checkDir present = %+v", st)
	}

	// InstallUbuntu fallback to openjdk-17 when 21 is unavailable.
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	fakeExec(t, bin, "sudo", `echo "$@" >> "`+log+`"`)
	fakeExec(t, bin, "apt-cache", "exit 1")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	if err := InstallUbuntu(true); err != nil {
		t.Fatalf("InstallUbuntu fallback: %v", err)
	}
	data, _ := os.ReadFile(log)
	if !strings.Contains(string(data), "openjdk-17-jdk") {
		t.Fatalf("Ubuntu install args = %q", data)
	}
	if err := Install("arch", 0, "", false); err == nil {
		t.Fatal("Install arch without --yes should fail")
	}
	if err := Install("debian", 0, "", false); err == nil {
		t.Fatal("Install debian without --yes should fail")
	}
	if err := Install("cachyos", 0, "", false); err == nil {
		t.Fatal("Install cachyos without --yes should fail")
	}

	// WriteEnv appends the source line once to existing rc files.
	rcHome := t.TempDir()
	t.Setenv("HOME", rcHome)
	t.Setenv("APPKIT_HOME", filepath.Join(rcHome, ".appkit"))
	if err := os.WriteFile(filepath.Join(rcHome, ".bashrc"), []byte("# existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rcHome, ".zshrc"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteEnv("/sdk", ""); err != nil {
		t.Fatal(err)
	}
	if err := WriteEnv("/sdk", ""); err != nil {
		t.Fatal(err)
	}
	bashrc, _ := os.ReadFile(filepath.Join(rcHome, ".bashrc"))
	if strings.Count(string(bashrc), ".appkit/env") != 1 {
		t.Fatalf("bashrc = %q", bashrc)
	}
	// WriteEnv with no HOME still writes the env file.
	t.Setenv("HOME", "")
	if err := WriteEnv("/sdk", "29"); err != nil {
		t.Fatalf("WriteEnv no HOME: %v", err)
	}

	// InstallSDK with a zip-downloaded sdkmanager stub.
	sdkHome := t.TempDir()
	t.Setenv("HOME", sdkHome)
	t.Setenv("APPKIT_HOME", filepath.Join(sdkHome, ".appkit"))
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	for name, body := range map[string]string{
		"cmdline-tools/bin/sdkmanager":    "#!/bin/sh\nexit 0\n",
		"cmdline-tools/source.properties": "Pkg.Revision=16.0\n",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zpath := filepath.Join(t.TempDir(), "tools.zip")
	if err := os.WriteFile(zpath, zbuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, _ := exec.LookPath("cp")
	curlBin := t.TempDir()
	fakeExec(t, curlBin, "curl", `out=""; while [ "$#" -gt 0 ]; do if [ "$1" = "-o" ]; then shift; out="$1"; fi; shift; done; "`+cp+`" "`+zpath+`" "$out"`)
	t.Setenv("PATH", curlBin+string(os.PathListSeparator)+"/usr/bin:/bin")
	if err := InstallSDK(35, "", true); err != nil {
		t.Fatalf("InstallSDK downloaded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sdkHome, ".appkit", "sdk", "cmdline-tools", "latest", "bin", "sdkmanager")); err != nil {
		t.Fatalf("downloaded sdkmanager missing: %v", err)
	}
	// Zip error path.
	badZip := t.TempDir()
	fakeExec(t, badZip, "curl", `out=""; while [ "$#" -gt 0 ]; do if [ "$1" = "-o" ]; then shift; out="$1"; fi; shift; done; printf notazip > "$out"`)
	t.Setenv("PATH", badZip+string(os.PathListSeparator)+"/usr/bin:/bin")
	if err := downloadCmdlineTools(t.TempDir()); err == nil {
		t.Fatal("downloadCmdlineTools with invalid zip should fail")
	}
}
