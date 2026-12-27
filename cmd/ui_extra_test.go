//go:build !android

package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	_ = w.Close()
	os.Stdout = old
	out := <-done
	_ = r.Close()
	return out
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	fn()
	_ = w.Close()
	os.Stderr = old
	out := <-done
	_ = r.Close()
	return out
}

func TestUIStyleHelpers(t *testing.T) {
	old := enabled
	defer func() { enabled = old }()

	enabled = false
	if got := Red("x"); got != "x" {
		t.Fatalf("Red disabled = %q", got)
	}
	if got := wrap("31", ""); got != "" {
		t.Fatalf("wrap disabled empty = %q", got)
	}

	enabled = true
	if got := Red("x"); got != "\x1b[31mx\x1b[0m" {
		t.Fatalf("Red enabled = %q", got)
	}
	if got := wrap("31", ""); got != "" {
		t.Fatalf("wrap enabled empty = %q", got)
	}
	for name, got := range map[string]string{
		"Bold": Bold("x"), "Dim": Dim("x"), "Green": Green("x"),
		"Yellow": Yellow("x"), "Blue": Blue("x"), "Magenta": Magenta("x"),
		"Cyan": Cyan("x"), "Gray": Gray("x"),
	} {
		if !strings.Contains(got, "x") || !strings.HasPrefix(got, "\x1b[") {
			t.Errorf("%s = %q", name, got)
		}
	}
	for name, got := range map[string]string{
		"OK": OK(), "Fail": Fail(), "WarnSym": WarnSym(), "StepSym": StepSym(), "Dot": Dot(),
	} {
		if got == "" {
			t.Errorf("%s returned empty", name)
		}
	}
}

func TestUIPrintingFunctions(t *testing.T) {
	old := enabled
	enabled = false
	defer func() { enabled = old }()

	out := captureStdout(t, func() {
		Section("Title")
		Step("step")
		Success("ok")
		Failure("bad")
		Warning("warn")
		Info("info")
		Detail("detail")
		Banner("sub")
		Printf("n=%d", 3)
		Print("plain")
		Box("BoxTitle", "line1", "line2")
	})
	for _, want := range []string{
		"Title", "step", "ok", "bad", "warn", "info", "detail",
		"sub", "n=3", "plain", "BoxTitle", "line1", "line2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q in:\n%s", want, out)
		}
	}
	errOut := captureStderr(t, func() { Errorf("boom %d", 9) })
	if !strings.Contains(errOut, "boom 9") {
		t.Errorf("stderr = %q", errOut)
	}
}
