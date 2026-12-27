//go:build linux && !android

package shortcut

import (
	"errors"
	"os"
	"testing"
	"time"
	"unsafe"
)

func stubVar[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func TestRegisterLinuxStubbedPaths(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if _, err := Register(Hotkey{Key: KeyA}, func() {}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Wayland Register = %v, want ErrUnsupported", err)
	}
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	if _, err := Register(Hotkey{Key: KeyA}, func() {}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("empty DISPLAY Register = %v, want ErrUnsupported", err)
	}
	t.Setenv("DISPLAY", ":99")
	if err := loadX11(); err != nil {
		t.Skipf("libX11 unavailable: %v", err)
	}
	if _, err := Register(Hotkey{Key: Key(60000)}, func() {}); err == nil {
		t.Fatal("unknown key should fail")
	}

	stubVar(t, &xOpenDisplay, func(name uintptr) uintptr { return 0 })
	if _, err := Register(Hotkey{Key: KeyA}, func() {}); err == nil {
		t.Fatal("nil display should fail")
	}
	stubVar(t, &xOpenDisplay, func(name uintptr) uintptr { return 1 })
	stubVar(t, &xCloseDisplay, func(display uintptr) int32 { return 0 })
	stubVar(t, &xStringToKeysym, func(name string) uintptr { return 0 })
	if _, err := Register(Hotkey{Key: KeyA}, func() {}); err == nil {
		t.Fatal("unknown keysym should fail")
	}
	stubVar(t, &xStringToKeysym, func(name string) uintptr { return 2 })
	stubVar(t, &xKeysymToKeycode, func(display, keysym uintptr) uint8 { return 0 })
	if _, err := Register(Hotkey{Key: KeyA}, func() {}); err == nil {
		t.Fatal("keysym without keycode should fail")
	}
	stubVar(t, &xKeysymToKeycode, func(display, keysym uintptr) uint8 { return 3 })
	stubVar(t, &xDefaultRootWindow, func(display uintptr) uintptr { return 4 })
	stubVar(t, &xSelectInput, func(display, window, mask uintptr) int32 { return 0 })
	stubVar(t, &xGrabKey, func(display uintptr, keycode int32, modifiers uint32, grabWindow uintptr, ownerEvents, pointerMode, keyboardMode int32) int32 {
		return 0
	})
	stubVar(t, &xUngrabKey, func(display uintptr, keycode int32, modifiers uint32, grabWindow uintptr) int32 { return 0 })
	stubVar(t, &xSync, func(display uintptr, discard int32) int32 { return 0 })
	stubVar(t, &xConnectionNumber, func(display uintptr) int32 { return -1 })
	if _, err := Register(Hotkey{Key: KeyA}, func() {}); err == nil {
		t.Fatal("negative X connection fd should fail")
	}

	// Success path: event callback fires, then unregister cleans up.
	xr, xw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = xw.Close(); _ = xr.Close() }()
	stubVar(t, &xConnectionNumber, func(display uintptr) int32 { return int32(xr.Fd()) })
	pending := 1
	stubVar(t, &xPending, func(display uintptr) int32 {
		if pending > 0 {
			pending--
			return 1
		}
		return 0
	})
	stubVar(t, &xNextEvent, func(display, event uintptr) int32 {
		ev := (*xKeyEvent)(eventPtr(event))
		*ev = xKeyEvent{Type: xKeyPress, Keycode: 3, State: xControlMask}
		return 0
	})
	done := make(chan struct{})
	stubVar(t, &xCloseDisplay, func(display uintptr) int32 {
		close(done)
		return 0
	})
	fired := make(chan struct{}, 1)
	unreg, err := Register(Hotkey{Mods: []Modifier{ModCtrl}, Key: KeyA}, func() { fired <- struct{}{} })
	if err != nil {
		t.Fatalf("Register success path: %v", err)
	}
	select {
	case <-fired:
	case <-time.After(2 * time.Second):
		t.Fatal("handler was not invoked on matching key event")
	}
	unreg()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("unregister did not clean up the X display")
	}
}

func eventPtr(u uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&u))
}
