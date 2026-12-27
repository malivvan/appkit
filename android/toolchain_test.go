package android

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportAllOK(t *testing.T) {
	r := Report{Checks: []Status{
		{Name: "go", OK: true},
		{Name: "emulator", Optional: true},
	}}
	if !r.AllOK() {
		t.Error("expected AllOK with only an optional failure")
	}
	r.Checks = append(r.Checks, Status{Name: "jdk", OK: false})
	if r.AllOK() {
		t.Error("expected !AllOK with a required failure")
	}
}

func TestDefaultNDKVersionSet(t *testing.T) {
	if DefaultNDKVersion == "" {
		t.Error("DefaultNDKVersion must be set")
	}
}

func TestDistroReadable(t *testing.T) {
	if d := Distro(); d == "" {
		t.Error("Distro returned empty string")
	}
}

func TestInstallGuards(t *testing.T) {
	if err := InstallCachyOS(false); err == nil {
		t.Error("InstallCachyOS should refuse without --yes")
	}
	if err := InstallUbuntu(false); err == nil {
		t.Error("InstallUbuntu should refuse without --yes")
	}
	if err := WriteUdev(false); err == nil {
		t.Error("WriteUdev should refuse without --yes")
	}
}

func TestCmdlineToolsURL(t *testing.T) {
	if !strings.Contains(cmdlineToolsURL(), "commandlinetools") {
		t.Errorf("unexpected cmdline tools URL: %s", cmdlineToolsURL())
	}
}

func TestWriteEnvUsesAppkitHome(t *testing.T) {
	home := t.TempDir()
	appkitHome := filepath.Join(home, "appkit-home")
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", appkitHome)
	sdk, err := ManagedSDKDir()
	if err != nil {
		t.Fatal(err)
	}
	if sdk != filepath.Join(appkitHome, "sdk") {
		t.Fatalf("ManagedSDKDir = %q, want under APPKIT_HOME", sdk)
	}
	if err := WriteEnv(sdk, "29.0.14206865"); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(filepath.Join(appkitHome, "env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`APPKIT_HOME="` + appkitHome + `"`,
		`ANDROID_HOME="` + sdk + `"`,
		`ANDROID_SDK_ROOT="` + sdk + `"`,
		`ANDROID_NDK_HOME="` + filepath.Join(sdk, "ndk", "29.0.14206865") + `"`,
	} {
		if !strings.Contains(string(env), want) {
			t.Errorf("env file missing %q:\n%s", want, env)
		}
	}
	if strings.Contains(string(env), filepath.Join(home, "Android")) {
		t.Errorf("env file should point at the managed SDK:\n%s", env)
	}
}
