//go:build !android

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	android "github.com/malivvan/appkit/android"
)

func writeAdbStub(t *testing.T, dir string, exit int, extra string) string {
	t.Helper()
	p := filepath.Join(dir, "adb")
	script := "#!/bin/sh\n" + extra + "\necho \"$@\" >> \"" + filepath.Join(dir, "adb.log") + "\"\nexit " + itoa(exit) + "\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	if n > 0 {
		return "1"
	}
	return "-1"
}

func TestUpdateCLICommands(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key.hex")
	if err := runCLI(t, "update", "keygen", "--out", keyFile); err != nil {
		t.Fatalf("update keygen: %v", err)
	}
	priv, err := loadUpdatePrivateKey(keyFile)
	if err != nil {
		t.Fatalf("loadUpdatePrivateKey: %v", err)
	}
	pubHex := updatePublicKeyHex(priv)
	if len(pubHex) != 64 {
		t.Fatalf("public key hex length = %d", len(pubHex))
	}
	if err := runCLI(t, "update", "public", "--key", keyFile); err != nil {
		t.Fatalf("update public: %v", err)
	}
	t.Setenv(UpdatePrivateKeyEnv, strings.TrimSpace(readFile(t, keyFile)))
	if err := runCLI(t, "update", "public"); err != nil {
		t.Fatalf("update public via env: %v", err)
	}
	t.Setenv(UpdatePrivateKeyEnv, "")

	binary := filepath.Join(dir, "app-linux-amd64")
	if err := os.WriteFile(binary, []byte("release binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runCLI(t, "update", "sign", "--file", binary, "--key", keyFile); err != nil {
		t.Fatalf("update sign: %v", err)
	}
	if _, err := os.Stat(binary + ".sig"); err != nil {
		t.Fatalf("signature missing: %v", err)
	}
	sigOut := filepath.Join(dir, "custom.sig")
	if err := runCLI(t, "update", "sign", "--file", binary, "--key", keyFile, "--out", sigOut); err != nil {
		t.Fatalf("update sign --out: %v", err)
	}
	if err := runCLI(t, "update", "verify", "--file", binary, "--sig", binary+".sig", "--public", pubHex); err != nil {
		t.Fatalf("update verify: %v", err)
	}
	if err := runCLI(t, "update", "verify", "--file", binary, "--sig", binary+".sig", "--public", "zz"); err == nil {
		t.Fatal("verify with bad public key should fail")
	}
	if err := runCLI(t, "update", "sign-dir", "--dir", dir, "--key", keyFile, "--match", "app-linux"); err != nil {
		t.Fatalf("update sign-dir: %v", err)
	}
	// Error and validation paths.
	if err := runCLI(t, "update", "keygen"); err != nil {
		t.Fatalf("update keygen without --out: %v", err)
	}
	if err := runCLI(t, "update", "unknown"); err == nil {
		t.Fatal("expected error for unknown update subcommand")
	}
	if err := runCLI(t, "update", "sign"); err == nil {
		t.Fatal("expected error for sign without --file")
	}
	if err := runCLI(t, "update", "sign", "--file", binary); err == nil {
		t.Fatal("expected error for sign without key")
	}
	if err := runCLI(t, "update", "verify", "--file", binary); err == nil {
		t.Fatal("expected error for verify with missing flags")
	}
	if err := runCLI(t, "update", "sign-dir"); err == nil {
		t.Fatal("expected error for sign-dir without --dir")
	}
	emptyDir := t.TempDir()
	if err := runCLI(t, "update", "sign-dir", "--dir", emptyDir, "--key", keyFile); err == nil {
		t.Fatal("expected error for empty sign-dir")
	}
	if err := runCLI(t, "update", "public"); err == nil {
		t.Fatal("expected error for public without key")
	}
	if err := runCLI(t, "update", "public", "--key", filepath.Join(dir, "missing.hex")); err == nil {
		t.Fatal("expected error for missing key file")
	}
	if _, err := parseUpdatePrivateKey(""); err == nil {
		t.Fatal("parseUpdatePrivateKey empty should fail")
	}
	if _, err := parseUpdatePrivateKey("zz"); err == nil {
		t.Fatal("parseUpdatePrivateKey invalid hex should fail")
	}
	if _, err := parseUpdatePrivateKey("0102"); err == nil {
		t.Fatal("parseUpdatePrivateKey short key should fail")
	}
	if err := verifyUpdateSignature([]byte("x"), "zz", pubHex); err == nil {
		t.Fatal("verifyUpdateSignature bad sig should fail")
	}
	if err := verifyUpdateFile(binary, filepath.Join(dir, "missing.sig"), pubHex); err == nil {
		t.Fatal("verifyUpdateFile missing sig should fail")
	}
	if _, err := signUpdateFile(filepath.Join(dir, "missing"), priv, ""); err == nil {
		t.Fatal("signUpdateFile missing input should fail")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDevAndDeviceHelpers(t *testing.T) {
	dir := t.TempDir()
	adb := writeAdbStub(t, dir, 0, `if [ "$1" = "devices" ]; then echo "List of devices attached"; printf 'PHYS1\tdevice\nemulator-5554\tdevice\n'; exit 0; fi
if [ "$1" = "logcat" ]; then echo "01-01 I/appkit: hello"; echo "01-01 I/Other: ignored"; exit 0; fi
exit 0`)
	if got := firstDevice(adb); got != "PHYS1" {
		t.Fatalf("firstDevice = %q", got)
	}
	devs := listADBDevices(adb)
	if len(devs) != 2 || devs[0].serial != "PHYS1" || !devs[1].emulator {
		t.Fatalf("listADBDevices = %+v", devs)
	}
	if got := pickDevDevice(adb); got != "PHYS1" {
		t.Fatalf("pickDevDevice = %q", got)
	}
	emuOnly := writeAdbStub(t, t.TempDir(), 0, `if [ "$1" = "devices" ]; then printf 'emulator-5554\tdevice\n'; fi`)
	if got := pickDevDevice(emuOnly); got != "emulator-5554" {
		t.Fatalf("pickDevDevice emulator = %q", got)
	}
	if err := adbRunQuiet(adb, "PHYS1", "install", "-r", "x.apk"); err != nil {
		t.Fatalf("adbRunQuiet: %v", err)
	}
	fail := writeAdbStub(t, t.TempDir(), 1, `echo boom`)
	if err := adbRunQuiet(fail, "PHYS1", "install"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("adbRunQuiet failure = %v", err)
	}
	if err := filterLogcat(exec.Command(adb, "logcat")); err != nil {
		t.Fatalf("filterLogcat: %v", err)
	}
	if hostEmulatorABI() == "" {
		t.Fatal("hostEmulatorABI returned empty")
	}

	// PATH-based adb lookup for the CLI commands.
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPKIT_HOME", filepath.Join(t.TempDir(), "appkit"))
	if err := runCLI(t, "device"); err != nil {
		t.Fatalf("device command: %v", err)
	}
	if err := runCLI(t, "device", "bogus"); err == nil {
		t.Fatal("expected error for unknown device subcommand")
	}
	if err := runCLI(t, "logs", "--all"); err != nil {
		t.Fatalf("logs --all: %v", err)
	}
	if err := runCLI(t, "logs"); err != nil {
		t.Fatalf("logs filtered: %v", err)
	}

	// Clean command in a minimal project.
	proj := t.TempDir()
	cfg := android.Default()
	cfg.Name = "Clean Test"
	if err := cfg.Save(filepath.Join(proj, "appkit.yml")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(proj)
	if err := runCLI(t, "clean"); err != nil {
		t.Fatalf("clean: %v", err)
	}
	if _, err := os.Stat(filepath.Join(proj, "bin")); !os.IsNotExist(err) {
		t.Fatal("clean did not remove bin/")
	}
}

func TestBuildPackDoctorErrorPaths(t *testing.T) {
	proj := t.TempDir()
	cfg := android.Default()
	cfg.Name = "Coverage App"
	cfg.AppID = "com.example.coverage"
	cfg.Go.Dir = "."
	if err := cfg.Save(filepath.Join(proj, "appkit.yml")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(proj)
	t.Setenv("APPKIT_HOME", filepath.Join(t.TempDir(), "appkit"))
	t.Setenv("HOME", t.TempDir())

	if err := runCLI(t, "build", "--generate-only"); err != nil {
		t.Fatalf("build --generate-only: %v", err)
	}
	if err := runCLI(t, "pack", "--format", "android", "--generate-only"); err != nil {
		t.Fatalf("pack --format android --generate-only: %v", err)
	}
	if err := runCLI(t, "pack", "--format", "bogus"); err == nil {
		t.Fatal("expected error for unknown pack format")
	}
	// Doctor: JSON output and validation errors are enough to cover the command flow.
	_ = runCLI(t, "doctor", "--json")
	if err := runCLI(t, "doctor", "--udev"); err == nil {
		t.Fatal("doctor --udev without --yes should fail")
	}
	t.Setenv("PATH", t.TempDir())
	if err := runCLI(t, "doctor", "--fix"); err == nil {
		t.Fatal("doctor --fix without network tools should fail")
	}
}
