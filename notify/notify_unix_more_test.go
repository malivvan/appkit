//go:build (linux || freebsd || netbsd) && !android

package notify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNotifyCLIFallbacks(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls.log")
	t.Setenv("PATH", dir)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/appkit-bus")
	connMu.Lock()
	oldConn := conn
	conn = nil
	connMu.Unlock()
	t.Cleanup(func() {
		connMu.Lock()
		conn = oldConn
		connMu.Unlock()
	})

	writeScript(t, dir, "notify-send", `printf '%s\n' "$*" >> "`+log+`"`)
	if err := Show("app", "hello", "world"); err != nil {
		t.Fatalf("Show via notify-send: %v", err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "hello world -a app") {
		t.Fatalf("notify-send args = %q", data)
	}
	if err := ShowOpts("app", "t", "m", Options{Urgency: UrgencyCritical, IconData: []byte{1, 2, 3}}); err != nil {
		t.Fatalf("ShowOpts via notify-send: %v", err)
	}

	// Failing notify-send falls back to kdialog.
	writeScript(t, dir, "notify-send", "exit 1")
	writeScript(t, dir, "kdialog", `printf '%s\n' "$*" >> "`+log+`"`)
	if err := Show("app", "title2", "body2"); err != nil {
		t.Fatalf("Show via kdialog: %v", err)
	}
	data, _ = os.ReadFile(log)
	if !strings.Contains(string(data), "--passivepopup body2") {
		t.Fatalf("kdialog args = %q", data)
	}
	if err := kdialogAlert("t", "m", Options{Icon: "/tmp/icon.png"}); err != nil {
		t.Fatalf("kdialogAlert: %v", err)
	}
	if err := notifySendCLI("a", "t", "m", Options{Icon: "/tmp/icon.png", Urgency: UrgencyLow}); err == nil {
		t.Fatal("failing notify-send should return an error")
	}

	// No CLI tools available => ErrUnavailable.
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	if err := Show("app", "t", "m"); err == nil || !strings.Contains(err.Error(), "notifications unavailable") {
		t.Fatalf("Show without tools = %v, want ErrUnavailable", err)
	}

	// sessionBus failure path.
	if _, err := sessionBus(); err == nil {
		t.Fatal("sessionBus with invalid address should fail")
	}

	// Option validation errors.
	if err := ShowOpts("a", "t", "m", Options{Icon: "/x", IconData: []byte{1}}); err == nil {
		t.Fatal("expected validate error for both Icon and IconData")
	}
	if err := ShowOpts("a", "t", "m", Options{IconData: []byte{}}); err == nil {
		t.Fatal("expected validate error for empty IconData")
	}
}

func TestBeepAndAlert(t *testing.T) {
	for _, tc := range []struct {
		freq float64
		dur  int
	}{
		{0, 1}, {30000, 1}, {-10, 1}, {440, 0},
	} {
		if err := Beep(tc.freq, tc.dur); err != nil {
			t.Fatalf("Beep(%v,%d): %v", tc.freq, tc.dur, err)
		}
	}
	dir := t.TempDir()
	writeScript(t, dir, "notify-send", "exit 0")
	t.Setenv("PATH", dir)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/appkit-bus")
	connMu.Lock()
	oldConn := conn
	conn = nil
	connMu.Unlock()
	t.Cleanup(func() {
		connMu.Lock()
		conn = oldConn
		connMu.Unlock()
	})
	if err := Alert("app", "urgent", "msg", Options{}); err != nil {
		t.Fatalf("Alert: %v", err)
	}
}
