//go:build !windows && !darwin

package menu

import (
	"errors"
	"testing"
	"unsafe"
)

func TestUnsupportedPlatform(t *testing.T) {
	items := []Item{
		{
			Label:   "File",
			Submenu: []Item{{Label: "Quit", OnClick: func() {}}},
		},
	}
	if err := Set("test", items); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Set error = %v, want ErrUnsupported", err)
	}
	var dummy byte
	if err := Attach(unsafe.Pointer(&dummy), items); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Attach error = %v, want ErrUnsupported", err)
	}
	Remove() // must not panic
}
