package appkit

import (
	"bytes"
	"image/png"
	"testing"
)

func TestEmbeddedIconAccessor(t *testing.T) {
	icon := EmbeddedIcon()
	if len(icon) == 0 {
		t.Fatal("EmbeddedIcon returned empty bytes")
	}
	img, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		t.Fatalf("EmbeddedIcon is not a valid PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() <= 0 || b.Dy() <= 0 {
		t.Fatalf("EmbeddedIcon bounds = %v", b)
	}
}

func TestScaleIconPNG(t *testing.T) {
	scaled := ScaleIconPNG(EmbeddedIcon(), 32)
	if len(scaled) == 0 {
		t.Fatal("ScaleIconPNG returned nil for a valid PNG")
	}
	img, err := png.Decode(bytes.NewReader(scaled))
	if err != nil {
		t.Fatalf("scaled icon is not a valid PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 32 || b.Dy() != 32 {
		t.Fatalf("scaled bounds = %v, want 32x32", b)
	}
	if ScaleIconPNG(EmbeddedIcon(), 0) != nil {
		t.Fatal("ScaleIconPNG(size=0) should return nil")
	}
	if ScaleIconPNG(EmbeddedIcon(), maxIconSourceDim+1) != nil {
		t.Fatal("ScaleIconPNG(size > maxIconSourceDim) should return nil")
	}
	if ScaleIconPNG([]byte("not png"), 32) != nil {
		t.Fatal("ScaleIconPNG(garbage) should return nil")
	}
}
