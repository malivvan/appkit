//go:build !android

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	android "github.com/malivvan/appkit/android"
)

func writeDevProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cfg := android.Default()
	cfg.Name = "Dev Coverage"
	cfg.AppID = "com.example.devcoverage"
	cfg.Version = "1.0.0"
	if err := cfg.Save(filepath.Join(dir, "appkit.yml")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestStartEmulatorCoverage(t *testing.T) {
	dir := t.TempDir()
	sdk := filepath.Join(dir, "sdk")
	if err := os.MkdirAll(filepath.Join(sdk, "emulator"), 0o755); err != nil {
		t.Fatal(err)
	}
	emu := filepath.Join(sdk, "emulator", "emulator")
	emuScript := "#!/bin/sh\nif [ \"$1\" = \"-list-avds\" ]; then echo Pixel_7; exit 0; fi\nexit 0\n"
	if err := os.WriteFile(emu, []byte(emuScript), 0o755); err != nil {
		t.Fatal(err)
	}
	adb := filepath.Join(dir, "adb")
	adbScript := `#!/bin/sh
case "$*" in
  "devices") echo "List of devices attached"; printf 'emulator-5554\tdevice\n'; exit 0;;
  *"getprop sys.boot_completed"*) echo 1; exit 0;;
  *"logcat"*) echo "01-01 I/appkit: line"; echo "01-01 I/Other: drop"; exit 0;;
  *) echo "$@" >> "` + filepath.Join(dir, "adb.log") + `"; exit 0;;
esac
`
	if err := os.WriteFile(adb, []byte(adbScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", sdk)
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")
	t.Setenv("HOME", dir)
	t.Setenv("APPKIT_HOME", filepath.Join(dir, "appkit"))

	serial, err := startEmulator(adb)
	if err != nil {
		t.Fatalf("startEmulator: %v", err)
	}
	if serial != "emulator-5554" {
		t.Fatalf("startEmulator serial = %q", serial)
	}
	streamLogs(adb, serial)

	// Missing emulator binary.
	emptySDK := t.TempDir()
	t.Setenv("ANDROID_HOME", emptySDK)
	t.Setenv("PATH", t.TempDir())
	if _, err := startEmulator(adb); err == nil {
		t.Fatal("startEmulator without an emulator binary should fail")
	}

	// Emulator present but no AVDs.
	noAVD := filepath.Join(emptySDK, "emulator")
	if err := os.MkdirAll(noAVD, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(noAVD, "emulator"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", emptySDK)
	if _, err := startEmulator(adb); err == nil {
		t.Fatal("startEmulator with no AVDs should fail")
	}
}

func TestRunDevRunBuildAndPackErrors(t *testing.T) {
	proj := writeDevProject(t)
	t.Chdir(proj)
	configPathFlag = ""
	dir := t.TempDir()
	adb := writeAdbStub(t, dir, 0, `if [ "$1" = "devices" ]; then printf 'PHYS1\tdevice\n'; exit 0; fi`)
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")
	t.Setenv("HOME", dir)
	t.Setenv("APPKIT_HOME", filepath.Join(dir, "appkit"))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	_ = adb

	// These fail at the NDK compile step but exercise the full command setup.
	if err := runCLI(t, "dev", "--watch=false", "--logs=false"); err == nil {
		t.Fatal("dev without NDK should fail at compile")
	}
	if err := runCLI(t, "run"); err == nil {
		t.Fatal("run without NDK should fail at compile")
	}
	if err := runCLI(t, "build", "--compile-only"); err == nil {
		t.Fatal("build --compile-only without NDK should fail")
	}
	if err := runCLI(t, "pack", "--format", "linux", "--arch", "bogus"); err == nil {
		t.Fatal("pack linux with bogus arch should fail")
	}
	if err := runCLI(t, "pack", "--format", "msi", "--arch", "bogus"); err == nil {
		t.Fatal("pack msi with bogus arch should fail")
	}
	if err := runCLI(t, "pack", "--format", "all"); err == nil {
		// --format all starts with Android and fails at compile without an NDK.
		t.Fatal("pack --format all without NDK should fail at compile")
	}

	// Permission preset CLI.
	if err := runCLI(t, "perm", "preset", "keepalive"); err != nil {
		t.Fatalf("perm preset keepalive: %v", err)
	}
	cfg, err := android.Load(filepath.Join(proj, "appkit.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !containsString(cfg.Permissions, "foreground_service") {
		t.Fatal("keepalive preset was not applied")
	}
	if err := runCLI(t, "perm", "preset", "bogus"); err == nil {
		t.Fatal("unknown preset should fail")
	}
	if err := runCLI(t, "perm"); err != nil {
		t.Fatalf("perm help: %v", err)
	}

	// Device/logs errors without adb.
	t.Setenv("PATH", t.TempDir())
	if err := runCLI(t, "device"); err == nil {
		t.Fatal("device without adb should fail")
	}
	if err := runCLI(t, "logs"); err == nil {
		t.Fatal("logs without adb should fail")
	}
}

func TestMainAndColorHelpers(t *testing.T) {
	// Exercise the remaining helper branches without launching main().
	if !containsString([]string{"a", "b"}, "b") || containsString([]string{"a"}, "z") {
		t.Fatal("containsString mismatch")
	}
	if got := mergeUnique(nil, []string{"x", "x"}); len(got) != 1 || got[0] != "x" {
		t.Fatalf("mergeUnique = %v", got)
	}
	if hostEmulatorABI() == "" || !strings.Contains(hostEmulatorABI(), "_") {
		t.Fatalf("hostEmulatorABI = %q", hostEmulatorABI())
	}
}
