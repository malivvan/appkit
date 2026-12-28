//go:build !android

package main

import "testing"

func TestSystrayDemoMainWithoutSessionBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/appkit-systray-demo")
	main()
}
