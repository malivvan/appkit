//go:build windows

package menu

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/malivvan/purego"
)

const (
	wmCommand   = 0x0111
	gwlpWndProc = -4

	mfString    = 0x00000000
	mfGrayed    = 0x00000001
	mfChecked   = 0x00000008
	mfPopup     = 0x00000010
	mfSeparator = 0x00000800
)

var (
	winMenuOnce sync.Once
	winMenuErr  error

	u32CreateMenu        func() uintptr
	u32CreatePopupMenu   func() uintptr
	u32AppendMenuW       func(hMenu uintptr, uFlags uint32, uIDNewItem uintptr, lpNewItem *uint16) int32
	u32SetMenu           func(hWnd, hMenu uintptr) int32
	u32DrawMenuBar       func(hWnd uintptr) int32
	u32DestroyMenu       func(hMenu uintptr) int32
	u32GetWindowLongPtrW func(hWnd uintptr, index int32) uintptr
	u32SetWindowLongPtrW func(hWnd uintptr, index int32, newLong uintptr) uintptr
	u32CallWindowProcW   func(prev, hWnd, msg, wParam, lParam uintptr) uintptr
	u32DefWindowProcW    func(hWnd, msg, wParam, lParam uintptr) uintptr
)

func loadWinMenu() error {
	winMenuOnce.Do(func() {
		user32, err := syscall.LoadLibrary("user32.dll")
		if err != nil {
			winMenuErr = fmt.Errorf("menu: load user32.dll: %w", err)
			return
		}
		reg := func(fn any, name string) {
			if winMenuErr != nil {
				return
			}
			addr, e := syscall.GetProcAddress(user32, name)
			if e != nil {
				winMenuErr = fmt.Errorf("menu: resolve %s: %w", name, e)
				return
			}
			purego.RegisterFunc(fn, addr)
		}
		reg(&u32CreateMenu, "CreateMenu")
		reg(&u32CreatePopupMenu, "CreatePopupMenu")
		reg(&u32AppendMenuW, "AppendMenuW")
		reg(&u32SetMenu, "SetMenu")
		reg(&u32DrawMenuBar, "DrawMenuBar")
		reg(&u32DestroyMenu, "DestroyMenu")
		reg(&u32GetWindowLongPtrW, "GetWindowLongPtrW")
		reg(&u32SetWindowLongPtrW, "SetWindowLongPtrW")
		reg(&u32CallWindowProcW, "CallWindowProcW")
		reg(&u32DefWindowProcW, "DefWindowProcW")
	})
	return winMenuErr
}

func utf16p(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return nil
	}
	return p
}

type winMenuState struct {
	hwnd    uintptr
	hmenu   uintptr
	oldProc uintptr
}

var (
	winMenuMu   sync.Mutex
	winMenus    = map[uintptr]*winMenuState{}
	winHandlers = map[uint32]func(){}
	winProcCB   uintptr
	winProcOnce sync.Once
	winItemID   atomic.Uint32
)

func winRegisterHandler(fn func()) uint32 {
	id := winItemID.Add(1)
	winMenuMu.Lock()
	winHandlers[id] = fn
	winMenuMu.Unlock()
	return id
}

func winLookupHandler(id uint32) func() {
	winMenuMu.Lock()
	fn := winHandlers[id]
	winMenuMu.Unlock()
	return fn
}

func buildItems(root bool, items []Item) (uintptr, error) {
	var hmenu uintptr
	if root {
		hmenu = u32CreateMenu()
	} else {
		hmenu = u32CreatePopupMenu()
	}
	if hmenu == 0 {
		return 0, errors.New("menu: CreateMenu/CreatePopupMenu failed")
	}
	for _, it := range items {
		if it.Separator {
			u32AppendMenuW(hmenu, mfSeparator, 0, nil)
			continue
		}
		if len(it.Submenu) > 0 {
			sub, err := buildItems(false, it.Submenu)
			if err != nil {
				u32DestroyMenu(hmenu)
				return 0, err
			}
			u32AppendMenuW(hmenu, mfPopup, sub, utf16p(it.Label))
			continue
		}
		flags := uint32(mfString)
		if it.Checked {
			flags |= mfChecked
		}
		if it.Disabled {
			flags |= mfGrayed
		}
		text := it.Label
		if it.Key != "" {
			text = it.Label + "\t" + it.Key
		}
		var id uintptr
		if it.OnClick != nil {
			id = uintptr(winRegisterHandler(it.OnClick))
		}
		u32AppendMenuW(hmenu, flags, id, utf16p(text))
	}
	return hmenu, nil
}

func winMenuWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	if msg == wmCommand {
		id := uint32(wparam & 0xFFFF)
		if fn := winLookupHandler(id); fn != nil {
			fn()
			return 0
		}
	}
	winMenuMu.Lock()
	st := winMenus[hwnd]
	winMenuMu.Unlock()
	if st != nil && st.oldProc != 0 {
		return u32CallWindowProcW(st.oldProc, hwnd, msg, wparam, lparam)
	}
	return u32DefWindowProcW(hwnd, msg, wparam, lparam)
}

func setNative(id string, items []Item) error {
	return errors.New("menu: on Windows use menu.Attach(hwnd, items) with the window handle from View.Window")
}

func attachNative(handle unsafe.Pointer, items []Item) error {
	hwnd := uintptr(handle)
	if hwnd == 0 {
		return errors.New("menu: Attach requires a non-zero window handle (HWND)")
	}
	if err := loadWinMenu(); err != nil {
		return err
	}
	hmenu, err := buildItems(true, items)
	if err != nil {
		return err
	}
	winMenuMu.Lock()
	prev := winMenus[hwnd]
	winMenuMu.Unlock()

	var oldProc uintptr
	if prev != nil {
		// Already subclassed on this window: keep the original proc and swap
		// the menu without installing a second subclass.
		oldProc = prev.oldProc
	} else {
		oldProc = u32GetWindowLongPtrW(hwnd, gwlpWndProc)
		if oldProc == 0 {
			u32DestroyMenu(hmenu)
			return fmt.Errorf("menu: GetWindowLongPtrW failed for hwnd %#x", hwnd)
		}
		winProcOnce.Do(func() { winProcCB = purego.NewCallback(winMenuWndProc) })
		if u32SetWindowLongPtrW(hwnd, gwlpWndProc, winProcCB) == 0 {
			u32DestroyMenu(hmenu)
			return fmt.Errorf("menu: SetWindowLongPtrW failed for hwnd %#x", hwnd)
		}
	}
	u32SetMenu(hwnd, hmenu)
	u32DrawMenuBar(hwnd)
	winMenuMu.Lock()
	winMenus[hwnd] = &winMenuState{hwnd: hwnd, hmenu: hmenu, oldProc: oldProc}
	winMenuMu.Unlock()
	if prev != nil && prev.hmenu != 0 {
		u32DestroyMenu(prev.hmenu)
	}
	return nil
}

func removeNative() {
	if u32SetMenu == nil {
		return
	}
	winMenuMu.Lock()
	states := make([]*winMenuState, 0, len(winMenus))
	for _, s := range winMenus {
		states = append(states, s)
	}
	winMenus = map[uintptr]*winMenuState{}
	winHandlers = map[uint32]func(){}
	winMenuMu.Unlock()
	for _, s := range states {
		u32SetMenu(s.hwnd, 0)
		if s.oldProc != 0 {
			u32SetWindowLongPtrW(s.hwnd, gwlpWndProc, s.oldProc)
		}
		u32DrawMenuBar(s.hwnd)
		u32DestroyMenu(s.hmenu)
	}
}
