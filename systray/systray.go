// Package systray provides native desktop shell integration: a status icon
// with a menu in the OS tray/menu bar, native application menu bars, and
// pop-up context menus.
//
// Systray icons and their menus are supported on macOS (NSStatusItem), Windows
// (Shell_NotifyIcon) and Linux/BSD (D-Bus StatusNotifierItem with
// com.canonical.dbusmenu). Application menu bars are supported on macOS
// (NSApplication.mainMenu) and Windows (per-window menu bar; attach with the
// HWND from View.Window). Pop-up context menus are supported on macOS and
// Windows. Linux/BSD and Android return ErrUnsupported for application menu
// bars and standalone context menus - use the tray menu plus an in-page menu
// there.
//
// Everything is purego (no cgo); the native behaviour is ported from
// glaze/menu and appkit's tray implementation rather than depending on them.
package systray

import (
	"errors"
	"strconv"
	"strings"
	"unsafe"
)

// ErrUnsupported is returned when the platform cannot provide the requested
// tray or menu feature.
var ErrUnsupported = errors.New("systray: not supported on this platform")

// ErrAlreadyRunning is returned when an icon is already installed (only one tray
// per process).
var ErrAlreadyRunning = errors.New("systray: already running")

// Config describes the icon and its menu.
type Config struct {
	Title string

	Tooltip string

	OnClick func()

	OnDoubleClick func()

	OnRightClick func()

	Items []Item
}

// Item is one menu entry, shared by the tray menu, native application menus
// and context menus. A Separator draws a divider; a Checkbox toggles; a
// Submenu nests further Items; Key is an optional accelerator such as "Ctrl+N"
// or "Cmd+Shift+S" (mapped to macOS key equivalents and shown as text on
// Windows menu bars).
type Item struct {
	Label string

	Icon []byte

	Key string

	Checkbox bool

	Checked bool

	Disabled bool

	Separator bool

	Submenu []Item

	OnClick func()
}

// Set installs the tray icon and menu, which are rendered until Remove.
func Set(id string, icon []byte, conf Config) error { return set(id, icon, conf) }

// Remove tears down the tray icon.
func Remove() { remove() }

// Run installs the tray icon and blocks serving its event loop until Stop.
func Run(id string, icon []byte, conf Config) error { return run(id, icon, conf) }

// Stop stops a Run loop.
func Stop() { stop() }

// Bounds reports the tray icon's on-screen rectangle, or all zeros if it is not
// currently visible.
func Bounds() (x, y, w, h int) { return bounds() }

// SetMenu installs the application menu (macOS: the global menu bar). On
// Windows there is no process-wide menu bar - use AttachMenu with a window
// handle instead. On Linux/BSD and Android it returns ErrUnsupported.
func SetMenu(id string, items []Item) error { return setMenu(id, items) }

// AttachMenu attaches a menu bar to a window. handle is the native window
// pointer from View.Window (HWND on Windows; macOS ignores it and installs the
// global menu). On Linux/BSD and Android it returns ErrUnsupported.
func AttachMenu(handle unsafe.Pointer, items []Item) error { return attachMenu(handle, items) }

// RemoveMenu tears down any menu bar installed by SetMenu/AttachMenu.
func RemoveMenu() { removeMenu() }

// ShowContextMenu pops up items as a native context menu at the current
// pointer position. It blocks until the menu is dismissed and runs the chosen
// item's OnClick before returning. On Linux/BSD and Android it returns
// ErrUnsupported.
func ShowContextMenu(items []Item) error { return showContextMenu(items, -1, -1) }

// ShowContextMenuAt pops up items as a native context menu at the screen
// coordinates (x, y) using a top-left origin. It blocks until the menu is
// dismissed and runs the chosen item's OnClick before returning. On Linux/BSD
// and Android it returns ErrUnsupported.
func ShowContextMenuAt(items []Item, x, y int) error {
	return showContextMenu(items, x, y)
}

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
