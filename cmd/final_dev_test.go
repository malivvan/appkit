//go:build !android

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func finalWriteScript(t *testing.T, dir, name, body string) string {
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

func TestFinalDevCommandErrors(t *testing.T) {
	// No config.
	t.Chdir(t.TempDir())
	configPathFlag = ""
	if err := runDev("", "", false, false, time.Millisecond); err == nil {
		t.Fatal("runDev without config should fail")
	}

	root, cfg := setupFakeCmdToolchain(t)
	// Invalid ABI override.
	t.Setenv("FAKE_ADB_MODE", "")
	if err := runDev("", "not-an-abi", false, false, time.Millisecond); err == nil {
		t.Fatal("runDev invalid ABI should fail")
	}
	// Missing adb.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")
	if err := runDev("", "", false, false, time.Millisecond); err == nil {
		t.Fatal("runDev without adb should fail")
	}

	// Restore fake toolchain for devCycle failures.
	root, cfg = setupFakeCmdToolchain(t)
	adb, err := exec.LookPath("adb")
	if err != nil {
		adb = filepath.Join(root, "adb")
	}
	t.Setenv("FAKE_ADB_MODE", "install")
	if err := devCycle(cfg, adb, "PHYS1", root); err == nil {
		t.Fatal("devCycle install failure should fail")
	}
	t.Setenv("FAKE_ADB_MODE", "launch")
	if err := devCycle(cfg, adb, "PHYS1", root); err == nil {
		t.Fatal("devCycle launch failure should fail")
	}
	t.Setenv("FAKE_ADB_MODE", "")

	// Device/log helper error paths.
	if got := firstDevice("definitely-missing-adb"); got != "" {
		t.Fatalf("firstDevice missing = %q", got)
	}
	if err := filterLogcat(&exec.Cmd{Stdout: os.Stdout}); err == nil {
		t.Fatal("filterLogcat with Stdout set should fail")
	}
	if err := filterLogcat(exec.Command("definitely-missing-adb")); err == nil {
		t.Fatal("filterLogcat start failure should fail")
	}
	if devs := listADBDevices("definitely-missing-adb"); len(devs) != 0 {
		t.Fatalf("listADBDevices missing = %v", devs)
	}
	if err := adbRunQuiet("definitely-missing-adb", "S", "install"); err == nil {
		t.Fatal("adbRunQuiet missing adb should fail")
	}
}

func TestFinalStartEmulatorBranches(t *testing.T) {
	// No SDK.
	emptyHome := t.TempDir()
	t.Setenv("HOME", emptyHome)
	t.Setenv("APPKIT_HOME", filepath.Join(emptyHome, ".appkit"))
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	if _, err := startEmulator("adb"); err == nil {
		t.Fatal("startEmulator without SDK should fail")
	}

	// SDK without emulator binary and no emulator in PATH.
	sdk := filepath.Join(t.TempDir(), "sdk")
	if err := os.MkdirAll(sdk, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", sdk)
	t.Setenv("PATH", t.TempDir())
	if _, err := startEmulator("adb"); err == nil {
		t.Fatal("startEmulator without emulator binary should fail")
	}

	// emulator -list-avds failure.
	bin := t.TempDir()
	sdk2 := filepath.Join(t.TempDir(), "sdk")
	emuDir := filepath.Join(sdk2, "emulator")
	if err := os.MkdirAll(emuDir, 0o755); err != nil {
		t.Fatal(err)
	}
	emu := finalWriteScript(t, emuDir, "emulator", "exit 1")
	_ = emu
	t.Setenv("ANDROID_HOME", sdk2)
	if _, err := startEmulator("adb"); err == nil {
		t.Fatal("startEmulator list-avds failure should fail")
	}

	// Boot loop: first poll not booted -> sleeps once; second poll succeeds.
	sdk4 := filepath.Join(t.TempDir(), "sdk")
	emuDir4 := filepath.Join(sdk4, "emulator")
	if err := os.MkdirAll(emuDir4, 0o755); err != nil {
		t.Fatal(err)
	}
	finalWriteScript(t, emuDir4, "emulator", `if [ "$1" = "-list-avds" ]; then echo avd1; exit 0; fi; exit 0`)
	t.Setenv("ANDROID_HOME", sdk4)
	counter := filepath.Join(t.TempDir(), "count")
	adb := finalWriteScript(t, bin, "adb", `case "$1" in
devices)
  if [ -f "`+counter+`" ]; then printf 'List of devices attached\nemulator-5554\tdevice\n'; exit 0; fi
  echo x > "`+counter+`"
  printf 'List of devices attached\n'
  exit 0
;;
*)
  case "$*" in
    *getprop*) echo 1; exit 0 ;;
  esac
  exit 0
;;
esac`)
	_ = adb
	serial, err := startEmulator(filepath.Join(bin, "adb"))
	if err != nil || serial != "emulator-5554" {
		t.Fatalf("startEmulator boot loop = %q, %v", serial, err)
	}
}

func TestFinalWatchFingerprintBranches(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{".git", "bin", "node_modules", "src"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("ref"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bin", "out.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = watchFingerprint(root)
	_ = watchFingerprint(filepath.Join(root, "missing"))
}
