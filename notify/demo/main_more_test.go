//go:build !android

package main

import (
	"runtime"
	"testing"
)

func TestDemoMainWithUnavailableNotifications(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("native notification demo is not headless on this platform")
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/appkit-notify-demo")
	if icon, err := makeIconPNG(); err != nil || len(icon) == 0 {
		t.Fatalf("makeIconPNG = %d bytes, %v", len(icon), err)
	}
	main()
}
