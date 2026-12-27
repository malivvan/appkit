//go:build !android

package main

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestHostEmulatorABI(t *testing.T) {
	want := "x86_64"
	if runtime.GOARCH == "arm64" {
		want = "arm64-v8a"
	}
	if got := hostEmulatorABI(); got != want {
		t.Fatalf("hostEmulatorABI() = %q, want %q", got, want)
	}
}

func TestFilterLogcat(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh is not available on Windows")
	}
	c := exec.Command("sh", "-c", "printf 'hello\\nappkit line\\nAndroidRuntime: err\\n'")
	out := captureStdout(t, func() {
		if err := filterLogcat(c); err != nil {
			t.Errorf("filterLogcat: %v", err)
		}
	})
	if !strings.Contains(out, "appkit line") {
		t.Errorf("filtered output missing appkit line: %q", out)
	}
	if !strings.Contains(out, "AndroidRuntime: err") {
		t.Errorf("filtered output missing AndroidRuntime line: %q", out)
	}
	if strings.Contains(out, "hello") {
		t.Errorf("filtered output leaked non-matching line: %q", out)
	}
}
