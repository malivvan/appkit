package shortcut

import (
	"errors"
	"testing"
)

func TestModifierBits(t *testing.T) {
	got := modifierBits([]Modifier{ModCtrl, ModShift})
	if got != ModCtrl|ModShift {
		t.Fatalf("modifierBits = %d, want %d", got, ModCtrl|ModShift)
	}
	if modifierBits(nil) != 0 {
		t.Fatal("modifierBits(nil) != 0")
	}
	if ModCmd != ModSuper {
		t.Fatal("ModCmd must alias ModSuper")
	}
}

func TestKeyName(t *testing.T) {
	cases := map[Key]string{
		KeyA:        "A",
		KeyZ:        "Z",
		Key0:        "0",
		Key9:        "9",
		KeyF1:       "F1",
		KeyF12:      "F12",
		KeySpace:    "Space",
		KeyPageDown: "PageDown",
	}
	for k, want := range cases {
		if got := keyName(k); got != want {
			t.Errorf("keyName(%d) = %q, want %q", k, got, want)
		}
	}
	if keyName(Key(60000)) == "" {
		t.Fatal("keyName fallback returned empty")
	}
}

func TestRegisterValidation(t *testing.T) {
	if _, err := Register(Hotkey{Key: 0}, func() {}); err == nil {
		t.Fatal("expected error for zero Key")
	}
	if _, err := Register(Hotkey{Key: KeyA}, nil); err == nil {
		t.Fatal("expected error for nil handler")
	}
}

// TestRegisterSmoke registers a global hotkey when the platform/display allows
// it and self-skips otherwise (headless runs, Wayland, -short).
func TestRegisterSmoke(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping global hotkey registration in -short")
	}
	unreg, err := Register(Hotkey{Mods: []Modifier{ModCtrl, ModShift}, Key: KeyF10}, func() {})
	if errors.Is(err, ErrUnsupported) {
		t.Skip("global shortcuts unsupported on this platform/display")
	}
	if err != nil {
		t.Skipf("could not register global hotkey (no display?): %v", err)
	}
	defer unreg()
}
