//go:build !android

package main

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"
)

func TestGenerateIcon(t *testing.T) {
	data := generateIcon(22, color.RGBA{R: 0, G: 180, B: 80, A: 255})
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("generateIcon returned invalid PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 22 || b.Dy() != 22 {
		t.Fatalf("icon size = %dx%d, want 22x22", b.Dx(), b.Dy())
	}
	if small := generateIcon(2, color.RGBA{A: 255}); len(small) == 0 {
		t.Fatal("generateIcon(2) returned empty")
	}
}
