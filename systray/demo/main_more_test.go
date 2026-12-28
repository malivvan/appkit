//go:build !android

package main

import (
	"runtime"
	"testing"
)

func TestSystrayDemoMainWithoutSessionBus(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("systray.Run enters the native GUI event loop on this platform")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/appkit-systray-demo")
	main()
}
