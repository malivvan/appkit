//go:build linux && !android

package shortcut

import "testing"

func TestXKeysymName(t *testing.T) {
	cases := map[Key]string{
		KeyA:      "a",
		KeyZ:      "z",
		Key0:      "0",
		KeyF5:     "F5",
		KeySpace:  "space",
		KeyEnter:  "Return",
		KeyTab:    "Tab",
		KeyPageUp: "Prior",
		KeyPlus:   "plus",
	}
	for k, want := range cases {
		got, ok := xKeysymName(k)
		if !ok || got != want {
			t.Errorf("xKeysymName(%d) = %q, %v; want %q, true", k, got, ok, want)
		}
	}
	if _, ok := xKeysymName(Key(60000)); ok {
		t.Error("xKeysymName(unknown) should be ok=false")
	}
}

func TestXModifiers(t *testing.T) {
	got := xModifiers([]Modifier{ModCtrl, ModShift})
	if got != xControlMask|xShiftMask {
		t.Fatalf("xModifiers(ctrl+shift) = %#x", got)
	}
	if xModifiers([]Modifier{ModAlt}) != xMod1Mask {
		t.Fatal("ModAlt must map to Mod1Mask")
	}
	if xModifiers([]Modifier{ModSuper}) != xMod4Mask {
		t.Fatal("ModSuper must map to Mod4Mask")
	}
}
