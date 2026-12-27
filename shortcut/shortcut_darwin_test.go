//go:build darwin && !android

package shortcut

import "testing"

func TestMacVirtualKey(t *testing.T) {
	cases := map[Key]uint16{
		KeyA:      0x00,
		KeyS:      0x01,
		KeyQ:      0x0C,
		Key0:      0x1D,
		KeyF1:     0x7A,
		KeySpace:  0x31,
		KeyEnter:  0x24,
		KeyEscape: 0x35,
	}
	for k, want := range cases {
		got, ok := macVirtualKey(k)
		if !ok || got != want {
			t.Errorf("macVirtualKey(%d) = %#x, %v; want %#x, true", k, got, ok, want)
		}
	}
	if _, ok := macVirtualKey(Key(60000)); ok {
		t.Error("macVirtualKey(unknown) should be ok=false")
	}
}

func TestMacModifiers(t *testing.T) {
	if got := macModifiers([]Modifier{ModCtrl, ModShift}); got != controlKey|shiftKey {
		t.Fatalf("macModifiers(ctrl+shift) = %#x", got)
	}
	if macModifiers([]Modifier{ModAlt}) != optionKey {
		t.Fatal("ModAlt must map to optionKey")
	}
	if macModifiers([]Modifier{ModSuper}) != cmdKey {
		t.Fatal("ModSuper must map to cmdKey")
	}
}
