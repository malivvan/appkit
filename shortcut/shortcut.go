// Package shortcut registers system-wide keyboard shortcuts (global hotkeys)
// on desktop platforms. It uses purego (no cgo); the native behaviour is ported
// from golang.design/x/hotkey rather than depending on it (that package uses
// cgo on macOS/Linux, which appkit's no-cgo rule forbids).
//
// Supported: macOS (Carbon RegisterEventHotKey), Windows (RegisterHotKey) and
// Linux/X11 (XGrabKey). Wayland, the BSDs and Android return ErrUnsupported.
//
// The handler may be invoked from a dedicated pump goroutine (Windows/Linux) or
// the main run loop (macOS), never guaranteed to be the appkit UI thread.
// Re-enter the UI with View.Window(func(unsafe.Pointer)) or the goroutine-safe
// View methods.
package shortcut

import (
	"errors"
	"fmt"
)

// ErrUnsupported is returned on platforms or display servers where global
// shortcuts cannot be registered (Wayland, BSDs, Android).
var ErrUnsupported = errors.New("shortcut: not supported on this platform")

// Modifier is a bit set of keyboard modifiers.
type Modifier uint32

const (
	ModCtrl Modifier = 1 << iota
	ModShift
	ModAlt
	ModSuper // Windows key; Command key on macOS

	// ModCmd is an alias for ModSuper on macOS.
	ModCmd = ModSuper
)

// Key is a platform-independent virtual key.
type Key uint16

const (
	KeyA Key = iota + 1
	KeyB
	KeyC
	KeyD
	KeyE
	KeyF
	KeyG
	KeyH
	KeyI
	KeyJ
	KeyK
	KeyL
	KeyM
	KeyN
	KeyO
	KeyP
	KeyQ
	KeyR
	KeyS
	KeyT
	KeyU
	KeyV
	KeyW
	KeyX
	KeyY
	KeyZ
	Key0
	Key1
	Key2
	Key3
	Key4
	Key5
	Key6
	Key7
	Key8
	Key9
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
	KeySpace
	KeyEnter
	KeyEscape
	KeyTab
	KeyBackspace
	KeyDelete
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyPlus
	KeyMinus
	KeyComma
	KeyPeriod
	KeySlash
)

// Hotkey is a modifier+key combination.
type Hotkey struct {
	Mods []Modifier
	Key  Key
}

// Register registers h as a global hotkey and calls handler each time it is
// pressed. It returns a function that unregisters the hotkey. On unsupported
// platforms (Wayland, BSDs, Android) it returns ErrUnsupported.
func Register(h Hotkey, handler func()) (unregister func(), err error) {
	if h.Key == 0 {
		return nil, errors.New("shortcut: zero Key")
	}
	if handler == nil {
		return nil, errors.New("shortcut: nil handler")
	}
	return register(h, handler)
}

// modifierBits ORs a modifier slice into a single mask.
func modifierBits(mods []Modifier) Modifier {
	var m Modifier
	for _, x := range mods {
		m |= x
	}
	return m
}

var specialKeyNames = map[Key]string{
	KeySpace:     "Space",
	KeyEnter:     "Enter",
	KeyEscape:    "Escape",
	KeyTab:       "Tab",
	KeyBackspace: "Backspace",
	KeyDelete:    "Delete",
	KeyUp:        "Up",
	KeyDown:      "Down",
	KeyLeft:      "Left",
	KeyRight:     "Right",
	KeyHome:      "Home",
	KeyEnd:       "End",
	KeyPageUp:    "PageUp",
	KeyPageDown:  "PageDown",
	KeyPlus:      "Plus",
	KeyMinus:     "Minus",
	KeyComma:     "Comma",
	KeyPeriod:    "Period",
	KeySlash:     "Slash",
}

// keyName returns a human-readable name for a Key.
func keyName(k Key) string {
	switch {
	case k >= KeyA && k <= KeyZ:
		return string(rune('A' + (k - KeyA)))
	case k >= Key0 && k <= Key9:
		return string(rune('0' + (k - Key0)))
	case k >= KeyF1 && k <= KeyF12:
		return fmt.Sprintf("F%d", int(k-KeyF1+1))
	}
	if s, ok := specialKeyNames[k]; ok {
		return s
	}
	return fmt.Sprintf("Key(%d)", k)
}
