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

func writeExe(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDetectWithFakeToolchain(t *testing.T) {
	home := t.TempDir()
	sdk := filepath.Join(home, "sdk")
	for _, d := range []string{
		filepath.Join(sdk, "platforms", "android-35"),
		filepath.Join(sdk, "build-tools", "35.0.0"),
		filepath.Join(sdk, "cmdline-tools", "latest", "bin"),
		filepath.Join(sdk, "platform-tools"),
		filepath.Join(sdk, "ndk", "29.0.14206865"),
		filepath.Join(sdk, "emulator"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeExe(t, filepath.Join(sdk, "cmdline-tools", "latest", "bin"), "sdkmanager", "exit 0")
	writeExe(t, filepath.Join(sdk, "platform-tools"), "adb", `if [ "$1" = "devices" ]; then echo "List of devices attached"; printf 'SERIAL123\tdevice\nEMU1\temulator\n'; exit 0; fi; exit 0`)
	writeExe(t, filepath.Join(sdk, "emulator"), "emulator", "exit 0")
	t.Setenv("ANDROID_HOME", sdk)
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))
	t.Setenv("HOME", home)

	javaHome := filepath.Join(home, "jdk")
	if err := os.MkdirAll(filepath.Join(javaHome, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeExe(t, filepath.Join(javaHome, "bin"), "java", `echo 'openjdk version "21.0.1" 2024-01-01' >&2`)
	t.Setenv("JAVA_HOME", javaHome)

	r := Detect(35, "")
	if !r.AllOK() {
		t.Fatalf("Detect reported !AllOK: %+v", r.Checks)
	}
	if r.Distro == "" {
		t.Fatal("Detect returned empty distro")
	}
	checks := map[string]Status{}
	for _, c := range r.Checks {
		checks[c.Name] = c
	}
	for _, name := range []string{"go", "jdk", "sdk", "platform", "build-tools", "ndk", "cmdline-tools", "adb", "emulator", "device"} {
		if c, ok := checks[name]; !ok || !c.OK {
			t.Errorf("check %q missing or not OK: %+v", name, c)
		}
	}
	if got, err := AdbPath(); err != nil || got != filepath.Join(sdk, "platform-tools", "adb") {
		t.Fatalf("AdbPath = %q, %v", got, err)
	}
	if devs := adbDevices(); len(devs) != 1 || devs[0] != "SERIAL123" {
		t.Fatalf("adbDevices = %v", devs)
	}
}

func TestDetectMissingAndOldToolchain(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")
	t.Setenv("JAVA_HOME", "")
	t.Setenv("PATH", t.TempDir())

	oldHome := filepath.Join(home, "oldjdk")
	if err := os.MkdirAll(filepath.Join(oldHome, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeExe(t, filepath.Join(oldHome, "bin"), "java", `echo 'openjdk version "11.0.2"' >&2`)
	t.Setenv("JAVA_HOME", oldHome)
	r := Detect(0, "")
	if r.AllOK() {
		t.Fatal("Detect with no toolchain should be incomplete")
	}
	foundOld := false
	for _, c := range r.Checks {
		if c.Name == "jdk" && strings.Contains(c.Detail, "too old") {
			foundOld = true
		}
	}
	if !foundOld {
		t.Fatalf("expected old JDK status, got %+v", r.Checks)
	}
	if _, err := FindSDK(); err == nil {
		t.Fatal("FindSDK should fail with empty HOME/env")
	}
	if _, err := FindNDK(); err == nil {
		t.Fatal("FindNDK should fail without SDK")
	}
	if _, err := runCmd("definitely-not-a-command"); err == nil {
		t.Fatal("runCmd on missing command should fail")
	}
	if major, _ := javaMajorVersion(); major != 11 {
		t.Fatalf("javaMajorVersion = %d, want 11", major)
	}
}

func TestInstallHelpersAndSDK(t *testing.T) {
	home := t.TempDir()
	appkitHome := filepath.Join(home, ".appkit")
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", appkitHome)
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")

	bin := t.TempDir()
	log := filepath.Join(bin, "calls.log")
	writeExe(t, bin, "sudo", `printf '%s\n' "$*" >> "`+log+`"; exit 0`)
	writeExe(t, bin, "apt-cache", `echo Package: stub`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")

	if err := InstallCachyOS(true); err != nil {
		t.Fatalf("InstallCachyOS: %v", err)
	}
	if err := InstallUbuntu(true); err != nil {
		t.Fatalf("InstallUbuntu: %v", err)
	}
	if err := WriteUdev(true); err != nil {
		t.Fatalf("WriteUdev: %v", err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "pacman") || !strings.Contains(string(data), "udev") {
		t.Fatalf("sudo calls = %q", data)
	}
	if !aptHasPackage("anything") {
		t.Fatal("aptHasPackage stub should succeed")
	}

	// A fake SDK manager in the managed SDK lets InstallSDK run without downloads.
	sdk := filepath.Join(appkitHome, "sdk")
	sdkmanagerDir := filepath.Join(sdk, "cmdline-tools", "latest", "bin")
	if err := os.MkdirAll(sdkmanagerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeExe(t, sdkmanagerDir, "sdkmanager", "exit 0")
	if err := InstallSDK(35, "29.0.14206865", false); err == nil || !strings.Contains(err.Error(), "would run") {
		t.Fatalf("InstallSDK without --yes = %v", err)
	}
	if err := InstallSDK(35, "29.0.14206865", true); err != nil {
		t.Fatalf("InstallSDK --yes: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appkitHome, "env")); err != nil {
		t.Fatalf("InstallSDK did not write env: %v", err)
	}
	if err := Install("unknown", 35, "", false); err == nil {
		t.Fatal("Install unknown without --yes should fail on SDK step")
	}
}

func TestDownloadFileAndCmdlineTools(t *testing.T) {
	// Build a small command-line tools zip archive.
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for _, name := range []string{"cmdline-tools/bin/sdkmanager", "cmdline-tools/source.properties"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("payload"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "tools.zip")
	if err := os.WriteFile(zipPath, zipBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	cpPath, err := exec.LookPath("cp")
	if err != nil {
		cpPath = "cp"
	}
	bin := t.TempDir()
	writeExe(t, bin, "curl", `out=""; while [ "$#" -gt 0 ]; do if [ "$1" = "-o" ] || [ "$1" = "-O" ]; then shift; out="$1"; fi; shift; done; "`+cpPath+`" "`+zipPath+`" "$out"`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	data, err := downloadFile("https://example.invalid/tools.zip")
	if err != nil {
		t.Fatalf("downloadFile: %v", err)
	}
	if !bytes.Equal(data, zipBuf.Bytes()) {
		t.Fatal("downloadFile returned wrong bytes")
	}

	sdk := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sdk, "cmdline-tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := downloadCmdlineTools(sdk); err != nil {
		t.Fatalf("downloadCmdlineTools: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sdk, "cmdline-tools", "latest", "bin", "sdkmanager")); err != nil {
		t.Fatalf("extracted sdkmanager missing: %v", err)
	}

	// wget fallback.
	wbin := t.TempDir()
	writeExe(t, wbin, "wget", `out="$3"; "`+cpPath+`" "`+zipPath+`" "$out"`)
	t.Setenv("PATH", wbin)
	if _, err := downloadFile("https://example.invalid/tools.zip"); err != nil {
		t.Fatalf("downloadFile via wget: %v", err)
	}

	// Neither curl nor wget.
	t.Setenv("PATH", t.TempDir())
	if _, err := downloadFile("https://example.invalid/tools.zip"); err == nil {
		t.Fatal("downloadFile without curl/wget should fail")
	}
	if err := removeAll(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatalf("removeAll missing: %v", err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	if err := runStreaming("sh", "-c", "exit 0"); err != nil {
		t.Fatalf("runStreaming: %v", err)
	}
	if err := runStreaming("sh", "-c", "exit 1"); err == nil {
		t.Fatal("runStreaming should report failure")
	}
}

func TestHomeAndConfigHelpers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("APPKIT_HOME", filepath.Join(home, "custom"))
	if got, err := AppkitHome(); err != nil || !strings.HasSuffix(got, "custom") {
		t.Fatalf("AppkitHome = %q, %v", got, err)
	}
	dir, err := ProjectScaffoldDir(filepath.Join(home, "My Project"))
	if err != nil || !strings.Contains(filepath.Base(dir), "my-project-") {
		t.Fatalf("ProjectScaffoldDir = %q, %v", dir, err)
	}
	if got := sanitizeProjectName("  My Weird__Name!! "); got != "my-weird__name" {
		t.Fatalf("sanitizeProjectName = %q", got)
	}
	if got := sanitizeProjectName("!!!"); got != "project" {
		t.Fatalf("sanitizeProjectName empty = %q", got)
	}
	if asString(42) != "42" || asString(true) != "true" || asString(nil) != "" {
		t.Fatal("asString mismatch")
	}
	if got := asStringSlice([]any{"a", 1}); len(got) != 2 || got[1] != "1" {
		t.Fatalf("asStringSlice = %v", got)
	}
	if asStringSlice("") != nil || asStringSlice("x")[0] != "x" || asStringSlice(3) != nil {
		t.Fatal("asStringSlice branches mismatch")
	}
}
