package systray

import (
	"testing"
	"unsafe"
)

func TestBoundsIdle(t *testing.T) {
	x, y, w, h := Bounds()
	if x != 0 || y != 0 || w != 0 || h != 0 {
		t.Fatalf("Bounds() with no active tray = (%d,%d,%d,%d), want (0,0,0,0)", x, y, w, h)
	}
}

func TestSentinels(t *testing.T) {
	if ErrUnsupported == nil || ErrAlreadyRunning == nil {
		t.Fatal("ErrUnsupported and ErrAlreadyRunning must be non-nil")
	}
	if ErrUnsupported == ErrAlreadyRunning {
		t.Fatal("ErrUnsupported and ErrAlreadyRunning must be distinct")
	}
}

func TestConfigSurface(t *testing.T) {
	cfg := Config{
		Title:         "title",
		Tooltip:       "tooltip",
		OnClick:       func() {},
		OnDoubleClick: func() {},
		OnRightClick:  func() {},
		Items: []Item{{
			Label:     "item",
			Icon:      []byte{4},
			Checkbox:  true,
			Checked:   true,
			Disabled:  false,
			Separator: false,
			Submenu:   []Item{{Label: "child", OnClick: func() {}}},
			OnClick:   func() {},
		}},
	}
	if cfg.Title != "title" || cfg.Items[0].Submenu[0].Label != "child" {
		t.Fatal("config surface mismatch")
	}
	expectSignature := func(func(string, []byte, Config) error) {}
	expectSignature(Set)
	expectSignature(Run)

	// The menu surface shares Item and is part of the same package.
	expectMenuSignature := func(func(string, []Item) error) {}
	expectMenuSignature(SetMenu)
	expectAttachSignature := func(func(unsafe.Pointer, []Item) error) {}
	expectAttachSignature(AttachMenu)
	expectContextSignature := func(func([]Item) error) {}
	expectContextSignature(ShowContextMenu)
	expectContextAtSignature := func(func([]Item, int, int) error) {}
	expectContextAtSignature(ShowContextMenuAt)
}

func TestParseAccelerator(t *testing.T) {
	cases := []struct {
		in   string
		want accelerator
		ok   bool
	}{
		{"Ctrl+N", accelerator{Ctrl: true, Key: "N"}, true},
		{"Cmd+Shift+S", accelerator{Super: true, Shift: true, Key: "S"}, true},
		{"Alt+F4", accelerator{Alt: true, Key: "F4"}, true},
		{"ctrl+alt+delete", accelerator{Ctrl: true, Alt: true, Key: "Delete"}, true},
		{"Cmd+Q", accelerator{Super: true, Key: "Q"}, true},
		{"F5", accelerator{Key: "F5"}, true},
		{"Win+Space", accelerator{Super: true, Key: "Space"}, true},
		{"", accelerator{}, false},
		{"Ctrl+", accelerator{}, false},
		{"Ctrl+Bogus+S", accelerator{}, false},
	}
	for _, tc := range cases {
		got, ok := parseAccelerator(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseAccelerator(%q) = %+v, %v; want %+v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
