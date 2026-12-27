//go:build linux && !android

package shortcut

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/malivvan/purego"
)

const (
	xKeyPressMask = 1 << 0
	xKeyPress     = 2

	xShiftMask   = 1 << 0
	xLockMask    = 1 << 1
	xControlMask = 1 << 2
	xMod1Mask    = 1 << 3 // Alt
	xMod2Mask    = 1 << 4 // usually NumLock
	xMod4Mask    = 1 << 6 // Super
)

type xKeyEvent struct {
	Type       int32
	Serial     uintptr
	SendEvent  int32
	Display    uintptr
	Window     uintptr
	Root       uintptr
	Subwindow  uintptr
	Time       uintptr
	X          int32
	Y          int32
	XRoot      int32
	YRoot      int32
	State      uint32
	Keycode    uint32
	SameScreen int32
}

var (
	x11Once sync.Once
	x11Err  error

	xOpenDisplay       func(name uintptr) uintptr
	xCloseDisplay      func(display uintptr) int32
	xDefaultRootWindow func(display uintptr) uintptr
	xStringToKeysym    func(name string) uintptr
	xKeysymToKeycode   func(display, keysym uintptr) uint8
	xGrabKey           func(display uintptr, keycode int32, modifiers uint32, grabWindow uintptr, ownerEvents, pointerMode, keyboardMode int32) int32
	xUngrabKey         func(display uintptr, keycode int32, modifiers uint32, grabWindow uintptr) int32
	xSelectInput       func(display, window, mask uintptr) int32
	xNextEvent         func(display, event uintptr) int32
	xPending           func(display uintptr) int32
	xSync              func(display uintptr, discard int32) int32
	xConnectionNumber  func(display uintptr) int32
)

func loadX11() error {
	x11Once.Do(func() {
		lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			lib, err = purego.Dlopen("libX11.so", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		}
		if err != nil {
			x11Err = fmt.Errorf("shortcut: load libX11: %w", err)
			return
		}
		reg := func(fn any, name string) {
			if x11Err != nil {
				return
			}
			addr, e := purego.Dlsym(lib, name)
			if e != nil {
				x11Err = fmt.Errorf("shortcut: resolve %s: %w", name, e)
				return
			}
			purego.RegisterFunc(fn, addr)
		}
		reg(&xOpenDisplay, "XOpenDisplay")
		reg(&xCloseDisplay, "XCloseDisplay")
		reg(&xDefaultRootWindow, "XDefaultRootWindow")
		reg(&xStringToKeysym, "XStringToKeysym")
		reg(&xKeysymToKeycode, "XKeysymToKeycode")
		reg(&xGrabKey, "XGrabKey")
		reg(&xUngrabKey, "XUngrabKey")
		reg(&xSelectInput, "XSelectInput")
		reg(&xNextEvent, "XNextEvent")
		reg(&xPending, "XPending")
		reg(&xSync, "XSync")
		reg(&xConnectionNumber, "XConnectionNumber")
	})
	return x11Err
}

func xModifiers(mods []Modifier) uint32 {
	m := modifierBits(mods)
	var out uint32
	if m&ModShift != 0 {
		out |= xShiftMask
	}
	if m&ModCtrl != 0 {
		out |= xControlMask
	}
	if m&ModAlt != 0 {
		out |= xMod1Mask
	}
	if m&ModSuper != 0 {
		out |= xMod4Mask
	}
	return out
}

// xKeysymName maps a Key to an X11 keysym name for XStringToKeysym.
func xKeysymName(k Key) (string, bool) {
	switch {
	case k >= KeyA && k <= KeyZ:
		return string(rune('a' + (k - KeyA))), true
	case k >= Key0 && k <= Key9:
		return string(rune('0' + (k - Key0))), true
	case k >= KeyF1 && k <= KeyF12:
		return fmt.Sprintf("F%d", int(k-KeyF1+1)), true
	}
	name, ok := map[Key]string{
		KeySpace:     "space",
		KeyEnter:     "Return",
		KeyEscape:    "Escape",
		KeyTab:       "Tab",
		KeyBackspace: "BackSpace",
		KeyDelete:    "Delete",
		KeyUp:        "Up",
		KeyDown:      "Down",
		KeyLeft:      "Left",
		KeyRight:     "Right",
		KeyHome:      "Home",
		KeyEnd:       "End",
		KeyPageUp:    "Prior",
		KeyPageDown:  "Next",
		KeyPlus:      "plus",
		KeyMinus:     "minus",
		KeyComma:     "comma",
		KeyPeriod:    "period",
		KeySlash:     "slash",
	}[k]
	return name, ok
}

func register(h Hotkey, handler func()) (func(), error) {
	// Wayland has no X11 root-window grab that works outside the focused
	// surface; report it as unsupported rather than silently failing.
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		return nil, ErrUnsupported
	}
	if os.Getenv("DISPLAY") == "" {
		return nil, ErrUnsupported
	}
	if err := loadX11(); err != nil {
		return nil, err
	}
	ksName, ok := xKeysymName(h.Key)
	if !ok {
		return nil, fmt.Errorf("shortcut: unsupported key %s", keyName(h.Key))
	}
	mods := xModifiers(h.Mods)

	display := xOpenDisplay(0)
	if display == 0 {
		return nil, errors.New("shortcut: cannot open X display")
	}
	keysym := xStringToKeysym(ksName)
	if keysym == 0 {
		xCloseDisplay(display)
		return nil, fmt.Errorf("shortcut: unknown X keysym %q", ksName)
	}
	keycode := xKeysymToKeycode(display, keysym)
	if keycode == 0 {
		xCloseDisplay(display)
		return nil, fmt.Errorf("shortcut: keysym %q has no keycode", ksName)
	}
	root := xDefaultRootWindow(display)
	xSelectInput(display, root, xKeyPressMask)
	ignored := []uint32{0, xLockMask, xMod2Mask, xLockMask | xMod2Mask}
	for _, ig := range ignored {
		xGrabKey(display, int32(keycode), mods|ig, root, 1, 1, 1)
	}
	xSync(display, 0)

	pr, pw, err := os.Pipe()
	if err != nil {
		for _, ig := range ignored {
			xUngrabKey(display, int32(keycode), mods|ig, root)
		}
		xSync(display, 0)
		xCloseDisplay(display)
		return nil, fmt.Errorf("shortcut: create wake pipe: %w", err)
	}
	xfd := xConnectionNumber(display)
	if xfd < 0 {
		_ = pr.Close()
		_ = pw.Close()
		for _, ig := range ignored {
			xUngrabKey(display, int32(keycode), mods|ig, root)
		}
		xSync(display, 0)
		xCloseDisplay(display)
		return nil, errors.New("shortcut: XConnectionNumber failed")
	}
	var stopOnce sync.Once
	go func() {
		// All Xlib access for this Display stays on this goroutine.
		defer func() { _ = pr.Close() }()
		cleanup := func() {
			for _, ig := range ignored {
				xUngrabKey(display, int32(keycode), mods|ig, root)
			}
			xSync(display, 0)
			xCloseDisplay(display)
		}
		var buf [24]uintptr // XEvent is 24 longs (192 bytes on 64-bit)
		mask := ^uint32(xLockMask | xMod2Mask)
		fds := []unix.PollFd{
			{Fd: int32(xfd), Events: unix.POLLIN},
			{Fd: int32(pr.Fd()), Events: unix.POLLIN},
		}
		for {
			// Drain any buffered/pending X events first.
			for xPending(display) > 0 {
				xNextEvent(display, uintptr(unsafe.Pointer(&buf[0])))
				ev := (*xKeyEvent)(unsafe.Pointer(&buf[0]))
				if ev.Type == xKeyPress && ev.Keycode == uint32(keycode) &&
					uint32(ev.State)&mask == mods {
					handler()
				}
			}
			// Block until the X socket has input or unregister closes the wake
			// pipe. The timeout is only a safety net in case Xlib buffered an
			// event internally without leaving data on the socket.
			n, err := unix.Poll(fds, 500)
			if err != nil {
				if errors.Is(err, unix.EINTR) {
					continue
				}
				cleanup()
				return
			}
			if n > 0 && fds[1].Revents != 0 {
				cleanup()
				return
			}
		}
	}()
	unregister := func() { stopOnce.Do(func() { _ = pw.Close() }) }
	return unregister, nil
}
