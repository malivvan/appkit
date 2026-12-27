//go:build !android

package main

import "testing"

func TestVisibleLenStripsANSI(t *testing.T) {
	plain := "APK ready"
	styled := "\x1b[1mAPK ready\x1b[0m"
	if visibleLen(plain) != len(plain) {
		t.Errorf("visibleLen(plain) = %d", visibleLen(plain))
	}
	if visibleLen(styled) != len(plain) {
		t.Errorf("visibleLen(styled) = %d, want %d", visibleLen(styled), len(plain))
	}
}

func TestPad(t *testing.T) {
	if got := pad("ab", 4); got != "ab  " {
		t.Errorf("pad = %q", got)
	}
	if got := pad("\x1b[36mab\x1b[0m", 4); visibleLen(got) != 4 {
		t.Errorf("pad styled visible length = %d", visibleLen(got))
	}
}
