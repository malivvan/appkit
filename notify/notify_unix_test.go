//go:build (linux || freebsd || netbsd) && !android

package notify

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestBytesToRGBA(t *testing.T) {
	const w, h = 8, 5
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	src.SetRGBA(2, 3, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	src.SetRGBA(7, 0, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	img, err := rgbaFromPNG(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
		t.Fatalf("decoded size = %dx%d, want %dx%d", b.Dx(), b.Dy(), w, h)
	}
	if got := img.RGBAAt(2, 3); got != (color.RGBA{R: 10, G: 20, B: 30, A: 255}) {
		t.Errorf("pixel (2,3) = %v, want opaque 10,20,30", got)
	}
	if got := img.RGBAAt(7, 0); got != (color.RGBA{R: 200, G: 100, B: 50, A: 255}) {
		t.Errorf("pixel (7,0) = %v, want opaque 200,100,50", got)
	}
}

func TestBytesToRGBAConvertsPaletted(t *testing.T) {
	pal := color.Palette{color.RGBA{R: 0, G: 0, B: 0, A: 255}, color.RGBA{R: 255, G: 0, B: 0, A: 255}}
	src := image.NewPaletted(image.Rect(0, 0, 4, 2), pal)
	src.SetColorIndex(0, 0, 1)
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	img, err := rgbaFromPNG(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := any(img).(*image.RGBA); !ok {
		t.Fatalf("decoded type = %T, want *image.RGBA", img)
	}
	if got := img.RGBAAt(0, 0); got != (color.RGBA{R: 255, A: 255}) {
		t.Errorf("palette index 1 pixel = %v, want red", got)
	}
}

func TestBytesToRGBARejectsGarbage(t *testing.T) {
	if _, err := rgbaFromPNG([]byte("this is not a png")); err == nil {
		t.Fatal("bytesToRGBA on garbage must return an error")
	}
}

func TestImageDataHintSignature(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	v := dbus.MakeVariant(iconPayloadHint(img))
	if got := v.Signature().String(); got != "(iiibiiay)" {
		t.Fatalf("image-data hint signature = %q, want (iiibiiay)", got)
	}
}

func TestUrgencyLabel(t *testing.T) {
	cases := map[int]string{0: "low", 2: "critical", 1: "normal", 42: "normal"}
	for level, want := range cases {
		if got := urgencyLabel(level); got != want {
			t.Errorf("urgencyLabel(%d) = %q, want %q", level, got, want)
		}
	}
}

func TestIconPathForCLI(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G'}
	icon, cleanup, err := iconPathForCLI(Options{IconData: png})
	if err != nil {
		t.Fatal(err)
	}
	if icon == "" {
		t.Fatal("IconData produced an empty icon path")
	}
	if _, err := os.Stat(icon); err != nil {
		t.Fatalf("temp icon missing: %v", err)
	}
	cleanup()
	if _, err := os.Stat(icon); !os.IsNotExist(err) {
		t.Fatalf("cleanup did not remove %s", icon)
	}

	if icon, cleanup, err := iconPathForCLI(Options{}); err != nil || icon != "" {
		t.Fatalf("empty options: icon=%q err=%v", icon, err)
	} else {
		cleanup()
	}

	dir := t.TempDir()
	existing := filepath.Join(dir, "icon.png")
	if err := os.WriteFile(existing, png, 0o644); err != nil {
		t.Fatal(err)
	}
	if icon, cleanup, err := iconPathForCLI(Options{Icon: existing}); err != nil || icon == "" {
		t.Fatalf("existing icon: %q %v", icon, err)
	} else {
		cleanup()
	}
	if icon, cleanup, err := iconPathForCLI(Options{Icon: "no-such-icon.png"}); err != nil || icon != "no-such-icon.png" {
		t.Fatalf("missing icon path fallback = %q %v", icon, err)
	} else {
		cleanup()
	}
}

func TestIconPayloadHintTruncatesSubimage(t *testing.T) {
	parent := image.NewRGBA(image.Rect(0, 0, 10, 10))
	sub := parent.SubImage(image.Rect(0, 0, 5, 5)).(*image.RGBA)
	hint := iconPayloadHint(sub)
	if hint.Width != 5 || hint.Height != 5 {
		t.Fatalf("hint size = %dx%d, want 5x5", hint.Width, hint.Height)
	}
	if int(hint.RowStride) != sub.Stride {
		t.Fatalf("stride = %d, want %d", hint.RowStride, sub.Stride)
	}
	if len(hint.Data) != int(hint.RowStride)*int(hint.Height) {
		t.Fatalf("data len = %d, want %d", len(hint.Data), int(hint.RowStride)*int(hint.Height))
	}
}
