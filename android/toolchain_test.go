package android

import (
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
