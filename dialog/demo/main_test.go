//go:build !android

package main

import "testing"

func TestDialogDemoMainHeadless(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	main()
}
