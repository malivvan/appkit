//go:build windows

package shortcut

import "testing"

func TestWinVirtualKey(t *testing.T) {
	cases := map[Key]uint32{
		KeyA:     0x41,
		KeyZ:     0x5A,
		Key0:     0x30,
		KeyF1:    0x70,
		KeyF12:   0x7B,
		KeySpace: 0x20,
		KeyEnter: 0x0D,
		KeyUp:    0x26,
	}
	for k, want := range cases {
		got, ok := winVirtualKey(k)
		if !ok || got != want {
			t.Errorf("winVirtualKey(%d) = %#x, %v; want %#x, true", k, got, ok, want)
		}
	}
	if _, ok := winVirtualKey(Key(60000)); ok {
		t.Error("winVirtualKey(unknown) should be ok=false")
	}
}

func TestWinModifiers(t *testing.T) {
	if got := winModifiers([]Modifier{ModCtrl, ModShift}); got != modControl|modShift {
		t.Fatalf("winModifiers(ctrl+shift) = %#x", got)
	}
	if winModifiers([]Modifier{ModAlt}) != modAlt {
		t.Fatal("ModAlt must map to MOD_ALT")
	}
	if winModifiers([]Modifier{ModSuper}) != modWin {
		t.Fatal("ModSuper must map to MOD_WIN")
	}
}
