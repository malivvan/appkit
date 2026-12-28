//go:build !android

package main

import (
	"runtime"
	"testing"
)

func TestDialogDemoMainHeadless(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("native dialog runs a modal UI on this platform")
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	main()
}
