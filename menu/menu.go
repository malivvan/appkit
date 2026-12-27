// Package menu installs native application menus on desktop platforms. It is
// purego (no cgo); the native behaviour is ported from glaze/menu rather than
// depending on it.
//
// macOS builds the global menu bar (NSApplication.mainMenu). Windows attaches a
// menu bar to a window (use Attach with the HWND from View.Window; a menu bar is
// only visible on a framed window). Linux, the BSDs and Android return
// ErrUnsupported — use App.Tray menus plus an in-page menu bar there.
package menu

import (
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"unsafe"
)

// ErrUnsupported is returned on platforms with no native application menu.
var ErrUnsupported = errors.New("menu: not supported on this platform")

// Item is one menu entry, kept consistent with tray.Item.
type Item struct {
	// Label is the visible text. Use "&File" style mnemonics on Windows if
	// desired.
	Label string

	// Key is an optional accelerator such as "Ctrl+N" or "Cmd+Shift+S".
	Key string

	// Disabled greys the item out (the zero value is enabled).
	Disabled bool

	// Checked draws a check mark next to the item.
	Checked bool

	// Separator draws a divider and ignores the other fields.
	Separator bool

	// Submenu nests further items.
	Submenu []Item

	// OnClick runs when the item is selected.
	OnClick func()
}

// Set installs the application menu (macOS: the global menu bar). On Windows
// there is no process-wide menu bar — use Attach with a window handle instead.
// On Linux/BSD/Android it returns ErrUnsupported.
func Set(id string, items []Item) error { return setNative(id, items) }

// Attach attaches a menu to a window. handle is the native window pointer from
// View.Window (HWND on Windows; macOS ignores it and installs the global menu).
// On Linux/BSD/Android it returns ErrUnsupported.
func Attach(handle unsafe.Pointer, items []Item) error { return attachNative(handle, items) }

// Remove tears down any menu installed by Set/Attach.
func Remove() { removeNative() }

var nextItemID atomic.Int32

func newItemID() int32 { return nextItemID.Add(1) }

// accelerator is a parsed "Ctrl+Shift+S" style shortcut.
type accelerator struct {
	Ctrl, Shift, Alt, Super bool
	Key                     string
}

// parseAccelerator parses a shortcut string like "Ctrl+Shift+S" or "Cmd+Q".
// The boolean is false for an empty or unparseable string.
func parseAccelerator(s string) (accelerator, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return accelerator{}, false
	}
	parts := strings.Split(s, "+")
	var a accelerator
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return accelerator{}, false
		}
		if i == len(parts)-1 {
			a.Key = normalizeKeyToken(p)
			continue
		}
		switch strings.ToLower(p) {
		case "ctrl", "control":
			a.Ctrl = true
		case "shift":
			a.Shift = true
		case "alt", "option", "opt":
			a.Alt = true
		case "cmd", "command", "super", "win", "meta":
			a.Super = true
		default:
			return accelerator{}, false
		}
	}
	if a.Key == "" {
		return accelerator{}, false
	}
	return a, true
}

func normalizeKeyToken(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 1 {
		return strings.ToUpper(s)
	}
	switch strings.ToLower(s) {
	case "space":
		return "Space"
	case "enter", "return":
		return "Return"
	case "escape", "esc":
		return "Escape"
	case "tab":
		return "Tab"
	case "backspace":
		return "Backspace"
	case "delete", "del":
		return "Delete"
	case "up":
		return "Up"
	case "down":
		return "Down"
	case "left":
		return "Left"
	case "right":
		return "Right"
	case "home":
		return "Home"
	case "end":
		return "End"
	case "pageup", "pgup":
		return "PageUp"
	case "pagedown", "pgdn":
		return "PageDown"
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "f") && len(low) > 1 {
		if n, err := strconv.Atoi(low[1:]); err == nil && n >= 1 && n <= 12 {
			return "F" + strconv.Itoa(n)
		}
	}
	return s
}
