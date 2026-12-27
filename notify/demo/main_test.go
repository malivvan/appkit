//go:build !android

package main

import (
	"bytes"
	"image/png"
	"testing"
	"time"
)

func TestMakeIconAndTimestamp(t *testing.T) {
	data, err := makeIconPNG()
	if err != nil {
		t.Fatalf("makeIconPNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("makeIconPNG returned invalid PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 48 || b.Dy() != 48 {
		t.Fatalf("icon size = %dx%d, want 48x48", b.Dx(), b.Dy())
	}
	ts := timestamp()
	if _, err := time.Parse("15:04:05", ts); err != nil {
		t.Fatalf("timestamp %q: %v", ts, err)
	}
}
