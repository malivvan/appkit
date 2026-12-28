//go:build !android

package main

import "testing"

func TestDemoMainWithUnavailableNotifications(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/appkit-notify-demo")
	if icon, err := makeIconPNG(); err != nil || len(icon) == 0 {
		t.Fatalf("makeIconPNG = %d bytes, %v", len(icon), err)
	}
	main()
}
