//go:build !android

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	android "github.com/malivvan/appkit/android"
)

func fakeCommand(t *testing.T, dir, name, body string) string {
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

func setupFakeCmdToolchain(t *testing.T) (root string, cfg *android.Config) {
	t.Helper()
	home := t.TempDir()
	sdk := filepath.Join(home, "sdk")
	ndk := filepath.Join(sdk, "ndk", android.DefaultNDKVersion)
	// Host tag on linux/darwin (the CI matrix) for clang scripts.
	host := "linux-x86_64"
	if _, err := os.Stat("/System/Library"); err == nil {
		host = "darwin-x86_64"
	}
	toolbin := filepath.Join(ndk, "toolchains", "llvm", "prebuilt", host, "bin")
	if err := os.MkdirAll(toolbin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"aarch64-linux-android", "x86_64-linux-android"} {
		if err := os.WriteFile(filepath.Join(toolbin, prefix+"24-clang"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(sdk, "platform-tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sdk, "platforms", "android-35"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sdk, "build-tools", "35.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	fakebin := filepath.Join(home, "fakebin")
	fakeCommand(t, fakebin, "go", `out=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-o" ]; then shift; out="$1"; fi
  shift
done
if [ -n "$out" ]; then mkdir -p "$(dirname "$out")"; printf fake > "$out"; fi
exit 0`)
	jdk := filepath.Join(home, "jdk")
	fakeCommand(t, filepath.Join(jdk, "bin"), "java", `if [ "$FAKE_JAVA_MODE" = "fail" ]; then exit 1; fi
if [ "$FAKE_JAVA_MODE" = "noapk" ]; then exit 0; fi
mkdir -p app/build/outputs/apk/debug app/build/outputs/apk/release
printf apk > app/build/outputs/apk/debug/app-debug.apk
printf apk > app/build/outputs/apk/release/app-release.apk
exit 0`)
	fakeCommand(t, fakebin, "adb", `if [ "$1" = "devices" ]; then
  if [ "$FAKE_ADB_MODE" = "nodevice" ]; then exit 0; fi
  printf 'List of devices attached\nPHYS1\tdevice\n'
  exit 0
fi
if [ "$FAKE_ADB_MODE" = "install" ]; then case "$*" in *install*) echo "install boom" >&2; exit 1;; esac; fi
if [ "$FAKE_ADB_MODE" = "launch" ]; then case "$*" in *"am start"*) echo "launch boom" >&2; exit 1;; esac; fi
if [ "$FAKE_ADB_MODE" = "logcat" ]; then echo "01-01 I/appkit: hi"; exit 0; fi
exit 0`)
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))
	t.Setenv("ANDROID_HOME", sdk)
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", ndk)
	t.Setenv("JAVA_HOME", jdk)
	t.Setenv("PATH", fakebin+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("FAKE_JAVA_MODE", "")
	t.Setenv("FAKE_ADB_MODE", "")

	root = t.TempDir()
	cfg = android.Default()
	cfg.Name = "CLI Coverage"
	cfg.AppID = "com.example.clicoverage"
	cfg.Version = "1.0.0"
	cfg.Go.Dir = "."
	cfg.Package = android.PackageConfig{
		Name: "cli-coverage", Binary: "cli-coverage", Backend: "gtk4",
		Desktop: true, Maintainer: "Test <t@example.com>", Description: "cli fixture",
	}
	if err := cfg.Save(filepath.Join(root, "appkit.yml")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "appkit.yml"), []byte("name: CLI Coverage\napp_id: com.example.clicoverage\nversion: 1.0.0\ngo:\n  dir: .\npackage:\n  name: cli-coverage\n  binary: cli-coverage\n  backend: gtk4\n  desktop: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module fixture\n\ngo 1.27.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	configPathFlag = ""
	return root, cfg
}

func TestCLIAndroidBuildRunDevFlows(t *testing.T) {
	_, _ = setupFakeCmdToolchain(t)

	// build variants
	if err := runCLI(t, "build", "--generate-only"); err != nil {
		t.Fatalf("build --generate-only: %v", err)
	}
	if err := runCLI(t, "build", "--compile-only"); err != nil {
		t.Fatalf("build --compile-only: %v", err)
	}
	if err := runCLI(t, "build", "--production", "--fat"); err != nil {
		t.Fatalf("build --production --fat: %v", err)
	}
	if err := runCLI(t, "build", "--abi", "bogus"); err == nil {
		t.Fatal("build with bogus ABI should fail")
	}

	// run: success, no device, install failure, launch failure.
	if err := runCLI(t, "run", "--device", "PHYS1"); err != nil {
		t.Fatalf("run: %v", err)
	}
	t.Setenv("FAKE_ADB_MODE", "nodevice")
	if err := runCLI(t, "run"); err == nil {
		t.Fatal("run without device should fail")
	}
	t.Setenv("FAKE_ADB_MODE", "install")
	if err := runCLI(t, "run", "--device", "PHYS1"); err == nil {
		t.Fatal("run with install failure should fail")
	}
	t.Setenv("FAKE_ADB_MODE", "launch")
	if err := runCLI(t, "run", "--device", "PHYS1"); err == nil {
		t.Fatal("run with launch failure should fail")
	}
	t.Setenv("FAKE_ADB_MODE", "")

	// dev: physical device, emulator device, and no device/emulator.
	if err := runCLI(t, "dev", "--watch=false", "--logs=false", "--device", "PHYS1"); err != nil {
		t.Fatalf("dev physical: %v", err)
	}
	if err := runCLI(t, "dev", "--watch=false", "--logs=false", "--device", "emulator-5554"); err != nil {
		t.Fatalf("dev emulator: %v", err)
	}
	t.Setenv("FAKE_ADB_MODE", "nodevice")
	if err := runCLI(t, "dev", "--watch=false", "--logs=false"); err == nil {
		t.Fatal("dev without device or emulator should fail")
	}
	t.Setenv("FAKE_ADB_MODE", "logcat")
	if err := runCLI(t, "dev", "--watch=false", "--logs=false", "--device", "PHYS1", "--abi", "arm64-v8a"); err != nil {
		t.Fatalf("dev abi override: %v", err)
	}
	t.Setenv("FAKE_ADB_MODE", "")

	// Pack formats that exercise android+linux and the failure paths of
	// windows/darwin with the fake toolchain.
	if err := runCLI(t, "pack", "--format", "android", "--generate-only"); err != nil {
		t.Fatalf("pack android generate-only: %v", err)
	}
	if err := runCLI(t, "pack", "--format", "android", "--compile-only"); err != nil {
		t.Fatalf("pack android compile-only: %v", err)
	}
	if err := runCLI(t, "pack", "--format", "deb", "--arch", "amd64", "--output", filepath.Join(t.TempDir(), "pkgs")); err != nil {
		t.Fatalf("pack deb: %v", err)
	}
	if err := runCLI(t, "pack", "--format", "msi", "--arch", "amd64"); err == nil {
		t.Fatal("pack msi with non-PE fake executable should fail")
	}
	if err := runCLI(t, "pack", "--format", "darwin"); err == nil {
		t.Fatal("pack darwin with non-Mach-O fake executable should fail")
	}
}

func TestCLIOtherErrorAndConfigBranches(t *testing.T) {
	// No config in cwd.
	empty := t.TempDir()
	t.Chdir(empty)
	configPathFlag = ""
	for _, args := range [][]string{
		{"build"},
		{"run"},
		{"dev", "--watch=false", "--logs=false"},
		{"clean"},
		{"perm", "list"},
	} {
		if err := runCLI(t, args...); err == nil {
			t.Errorf("appkit %v without appkit.yml should fail", args)
		}
	}
	// Force an incomplete toolchain regardless of host SDKs.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPKIT_HOME", filepath.Join(t.TempDir(), "appkit"))
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")
	if err := runCLI(t, "doctor", "--json", "--compile-sdk", "35", "--ndk-version", "29"); err == nil {
		t.Log("doctor unexpectedly succeeded") // either result is fine; covers JSON path
	}
	if err := runCLI(t, "doctor"); err == nil {
		t.Fatal("doctor without full toolchain should fail")
	}

	proj := t.TempDir()
	t.Chdir(proj)
	configPathFlag = ""
	// init validation + scaffold conflict
	if err := runCLI(t, "init", "--app-id", "bad"); err == nil {
		t.Fatal("init with invalid app id should fail")
	}
	if err := os.WriteFile("main.go", []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runCLI(t, "init", "--name", "Init", "--app-id", "com.example.init", "--scaffold", "--force"); err == nil {
		t.Fatal("init --scaffold with existing main.go should fail")
	}
	// perm error/hint paths
	if err := runCLI(t, "perm", "add", "camera"); err != nil {
		t.Fatal(err)
	}
	if err := runCLI(t, "perm", "add", "vpn", "accessibility", "usage_stats"); err != nil {
		t.Fatal(err)
	}
	if err := runCLI(t, "perm", "add", "--preset", "bogus"); err == nil {
		t.Fatal("unknown preset should fail")
	}
	if err := runCLI(t, "perm", "add", "bogus"); err == nil {
		t.Fatal("unknown permission should fail")
	}
	if err := runCLI(t, "perm", "remove", "bogus"); err == nil {
		t.Fatal("removing unknown permission should fail")
	}
	if err := runCLI(t, "perm", "list"); err != nil {
		t.Fatalf("perm list: %v", err)
	}
	if err := runCLI(t, "perm", "unknown"); err == nil {
		t.Fatal("unknown perm subcommand should fail")
	}
	// update CLI missing/invalid paths
	if err := runCLI(t, "update"); err != nil {
		t.Fatalf("update help: %v", err)
	}
	if err := runCLI(t, "update", "verify", "--file", "x", "--sig", "y", "--public", "zz"); err == nil {
		t.Fatal("verify with short public key should fail")
	}
	if err := runCLI(t, "update", "sign-dir", "--dir", "missing-dir"); err == nil {
		t.Fatal("sign-dir missing dir should fail")
	}

	// UI detect branches and Errorf.
	t.Setenv("NO_COLOR", "1")
	if detect() {
		t.Fatal("NO_COLOR should disable color")
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("FORCE_COLOR", "1")
	if !detect() {
		t.Fatal("FORCE_COLOR should enable color")
	}
	t.Setenv("FORCE_COLOR", "")
	t.Setenv("TERM", "dumb")
	if detect() {
		t.Fatal("TERM=dumb should disable color")
	}
	t.Setenv("TERM", "xterm")
	_ = detect()
	Errorf("test error %d", 1)
	if !strings.Contains(hostEmulatorABI(), "_") {
		t.Fatalf("hostEmulatorABI = %q", hostEmulatorABI())
	}
	if err := saveConfig("", android.Default()); err != nil {
		// saveConfig default writes appkit.yml in cwd; should succeed.
		t.Logf("saveConfig default: %v", err)
	}
	blocker := filepath.Join(proj, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := saveConfig(filepath.Join(blocker, "appkit.yml"), android.Default()); err == nil {
		t.Fatal("saveConfig with a file as parent should fail")
	}
}
