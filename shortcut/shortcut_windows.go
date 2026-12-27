//go:build windows

package shortcut

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/malivvan/purego"
)

const (
	wmHotkey = 0x0312
	wmQuit   = 0x0012

	modAlt      = 0x0001
	modControl  = 0x0002
	modShift    = 0x0004
	modWin      = 0x0008
	modNoRepeat = 0x4000
)

type msg struct {
	HWnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       struct{ X, Y int32 }
	LPrivate uint32
}

var (
	winOnce sync.Once
	winErr  error

	user32RegisterHotKey       func(hwnd uintptr, id int32, mods uint32, vk uint32) int32
	user32UnregisterHotKey     func(hwnd uintptr, id int32) int32
	user32GetMessageW          func(m *msg, hwnd uintptr, min, max uint32) int32
	user32PostThreadMessageW   func(id uint32, message uint32, wParam, lParam uintptr) int32
	kernel32GetCurrentThreadID func() uint32
)

func loadWin32() error {
	winOnce.Do(func() {
		user32, err := syscall.LoadLibrary("user32.dll")
		if err != nil {
			winErr = fmt.Errorf("shortcut: load user32.dll: %w", err)
			return
		}
		kernel32, err := syscall.LoadLibrary("kernel32.dll")
		if err != nil {
			winErr = fmt.Errorf("shortcut: load kernel32.dll: %w", err)
			return
		}
		reg := func(fn any, dll syscall.Handle, name string) {
			if winErr != nil {
				return
			}
			addr, e := syscall.GetProcAddress(dll, name)
			if e != nil {
				winErr = fmt.Errorf("shortcut: resolve %s: %w", name, e)
				return
			}
			purego.RegisterFunc(fn, addr)
		}
		reg(&user32RegisterHotKey, user32, "RegisterHotKey")
		reg(&user32UnregisterHotKey, user32, "UnregisterHotKey")
		reg(&user32GetMessageW, user32, "GetMessageW")
		reg(&user32PostThreadMessageW, user32, "PostThreadMessageW")
		reg(&kernel32GetCurrentThreadID, kernel32, "GetCurrentThreadId")
	})
	return winErr
}

var winHotkeyID atomic.Int32

func winModifiers(mods []Modifier) uint32 {
	m := modifierBits(mods)
	var out uint32
	if m&ModAlt != 0 {
		out |= modAlt
	}
	if m&ModCtrl != 0 {
		out |= modControl
	}
	if m&ModShift != 0 {
		out |= modShift
	}
	if m&ModSuper != 0 {
		out |= modWin
	}
	return out
}

func winVirtualKey(k Key) (uint32, bool) {
	switch {
	case k >= KeyA && k <= KeyZ:
		return uint32('A' + (k - KeyA)), true
	case k >= Key0 && k <= Key9:
		return uint32('0' + (k - Key0)), true
	case k >= KeyF1 && k <= KeyF12:
		return uint32(0x70 + (k - KeyF1)), true
	}
	vk, ok := map[Key]uint32{
		KeySpace: 0x20, KeyEnter: 0x0D, KeyEscape: 0x1B, KeyTab: 0x09,
		KeyBackspace: 0x08, KeyDelete: 0x2E,
		KeyUp: 0x26, KeyDown: 0x28, KeyLeft: 0x25, KeyRight: 0x27,
		KeyHome: 0x24, KeyEnd: 0x23, KeyPageUp: 0x21, KeyPageDown: 0x22,
		KeyPlus: 0xBB, KeyMinus: 0xBD, KeyComma: 0xBC, KeyPeriod: 0xBE, KeySlash: 0xBF,
	}[k]
	return vk, ok
}

func register(h Hotkey, handler func()) (func(), error) {
	if err := loadWin32(); err != nil {
		return nil, err
	}
	vk, ok := winVirtualKey(h.Key)
	if !ok {
		return nil, fmt.Errorf("shortcut: unsupported key %s", keyName(h.Key))
	}
	mods := winModifiers(h.Mods) | modNoRepeat
	id := winHotkeyID.Add(1)

	errc := make(chan error, 1)
	ready := make(chan struct{})
	done := make(chan struct{})
	var threadID uint32

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		threadID = kernel32GetCurrentThreadID()
		if user32RegisterHotKey(0, id, mods, vk) == 0 {
			errc <- fmt.Errorf("shortcut: RegisterHotKey failed (hotkey may already be in use)")
			close(ready)
			return
		}
		errc <- nil
		close(ready)
		var m msg
		for {
			r := user32GetMessageW(&m, 0, 0, 0)
			if r == 0 || r == -1 { // WM_QUIT or error
				return
			}
			if m.Message == wmHotkey && uintptr(id) == m.WParam {
				handler()
			}
		}
	}()
	<-ready
	if err := <-errc; err != nil {
		return nil, err
	}
	var once sync.Once
	unregister := func() {
		once.Do(func() {
			close(done)
			user32UnregisterHotKey(0, id)
			// Wake GetMessage so the pump observes WM_QUIT and exits.
			user32PostThreadMessageW(threadID, wmQuit, 0, 0)
		})
	}
	return unregister, nil
}
