//go:build darwin && !android

package shortcut

import (
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/malivvan/purego"
)

const (
	kEventClassKeyboard     = 0x6B657962 // 'keyb'
	kEventHotKeyPressed     = 5
	kEventParamDirectObject = 0x2D2D2D2D // '----'
	typeEventHotKeyID       = 0x686B6964 // 'hkid'

	cmdKey     = 0x0100
	shiftKey   = 0x0200
	optionKey  = 0x0800
	controlKey = 0x1000

	carbonSignature = 0x6170706B // 'appk'
)

type eventHotKeyID struct {
	Signature uint32
	ID        uint32
}

type eventTypeSpec struct {
	EventClass uint32
	EventKind  uint32
}

var (
	carbonOnce sync.Once
	carbonErr  error

	registerEventHotKey       func(hotKeyCode, hotKeyModifiers uint32, inHotKeyID eventHotKeyID, target uintptr, options uint32, outRef uintptr) int32
	unregisterEventHotKey     func(ref uintptr) int32
	getApplicationEventTarget func() uintptr
	installEventHandler       func(target, handler, numTypes, eventTypes, userData, outRef uintptr) int32
	getEventParameter         func(event uintptr, name, desiredType uint32, actualType, bufferSize, actualSize, outData uintptr) int32
)

func loadCarbon() error {
	carbonOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			carbonErr = fmt.Errorf("shortcut: load Carbon.framework: %w", err)
			return
		}
		reg := func(fn any, name string) {
			if carbonErr != nil {
				return
			}
			addr, e := purego.Dlsym(lib, name)
			if e != nil {
				carbonErr = fmt.Errorf("shortcut: resolve %s: %w", name, e)
				return
			}
			purego.RegisterFunc(fn, addr)
		}
		reg(&registerEventHotKey, "RegisterEventHotKey")
		reg(&unregisterEventHotKey, "UnregisterEventHotKey")
		reg(&getApplicationEventTarget, "GetApplicationEventTarget")
		reg(&installEventHandler, "InstallEventHandler")
		reg(&getEventParameter, "GetEventParameter")
	})
	return carbonErr
}

var (
	carbonMu        sync.Mutex
	carbonInstalled bool
	carbonCallback  uintptr
	carbonHotkeys   = map[uint32]func(){}
	carbonID        atomic.Uint32
)

func ensureCarbonHandler() error {
	carbonMu.Lock()
	defer carbonMu.Unlock()
	if carbonInstalled {
		return nil
	}
	if err := loadCarbon(); err != nil {
		return err
	}
	carbonCallback = purego.NewCallback(carbonHotkeyCallback)
	spec := eventTypeSpec{EventClass: kEventClassKeyboard, EventKind: kEventHotKeyPressed}
	var ref uintptr
	status := installEventHandler(getApplicationEventTarget(), carbonCallback, 1,
		uintptr(unsafe.Pointer(&spec)), 0, uintptr(unsafe.Pointer(&ref)))
	if status != 0 {
		return fmt.Errorf("shortcut: InstallEventHandler failed (OSStatus %d)", status)
	}
	carbonInstalled = true
	return nil
}

func carbonHotkeyCallback(callRef, eventRef, userData uintptr) uintptr {
	var hkid eventHotKeyID
	status := getEventParameter(eventRef, kEventParamDirectObject, typeEventHotKeyID,
		0, unsafe.Sizeof(hkid), 0, uintptr(unsafe.Pointer(&hkid)))
	if status == 0 {
		carbonMu.Lock()
		fn := carbonHotkeys[hkid.ID]
		carbonMu.Unlock()
		if fn != nil {
			fn()
		}
	}
	return 0
}

func macModifiers(mods []Modifier) uint32 {
	m := modifierBits(mods)
	var out uint32
	if m&ModCtrl != 0 {
		out |= controlKey
	}
	if m&ModShift != 0 {
		out |= shiftKey
	}
	if m&ModAlt != 0 {
		out |= optionKey
	}
	if m&ModSuper != 0 {
		out |= cmdKey
	}
	return out
}

// macVirtualKey maps a Key to a macOS virtual key code (kVK_ANSI_*, kVK_F*, ...).
func macVirtualKey(k Key) (uint16, bool) {
	code, ok := macKeyCodes[k]
	return code, ok
}

var macKeyCodes = map[Key]uint16{
	KeyA: 0x00, KeyS: 0x01, KeyD: 0x02, KeyF: 0x03, KeyH: 0x04, KeyG: 0x05,
	KeyZ: 0x06, KeyX: 0x07, KeyC: 0x08, KeyV: 0x09, KeyB: 0x0B, KeyQ: 0x0C,
	KeyW: 0x0D, KeyE: 0x0E, KeyR: 0x0F, KeyY: 0x10, KeyT: 0x11, KeyO: 0x1F,
	KeyU: 0x20, KeyI: 0x22, KeyP: 0x23, KeyL: 0x25, KeyJ: 0x26, KeyK: 0x28,
	KeyN: 0x2D, KeyM: 0x2E,

	Key0: 0x1D, Key1: 0x12, Key2: 0x13, Key3: 0x14, Key4: 0x15,
	Key5: 0x17, Key6: 0x16, Key7: 0x1A, Key8: 0x1C, Key9: 0x19,

	KeyF1: 0x7A, KeyF2: 0x78, KeyF3: 0x63, KeyF4: 0x76, KeyF5: 0x60, KeyF6: 0x61,
	KeyF7: 0x62, KeyF8: 0x64, KeyF9: 0x65, KeyF10: 0x6D, KeyF11: 0x67, KeyF12: 0x6F,

	KeySpace: 0x31, KeyEnter: 0x24, KeyEscape: 0x35, KeyTab: 0x30,
	KeyBackspace: 0x33, KeyDelete: 0x75,
	KeyUp: 0x7E, KeyDown: 0x7D, KeyLeft: 0x7B, KeyRight: 0x7C,
	KeyHome: 0x73, KeyEnd: 0x77, KeyPageUp: 0x74, KeyPageDown: 0x79,
	KeyPlus: 0x18, KeyMinus: 0x1B, KeyComma: 0x2B, KeyPeriod: 0x2F, KeySlash: 0x2C,
}

func register(h Hotkey, handler func()) (func(), error) {
	if err := ensureCarbonHandler(); err != nil {
		return nil, err
	}
	code, ok := macVirtualKey(h.Key)
	if !ok {
		return nil, fmt.Errorf("shortcut: unsupported key %s", keyName(h.Key))
	}
	id := carbonID.Add(1)
	carbonMu.Lock()
	carbonHotkeys[id] = handler
	carbonMu.Unlock()

	hkid := eventHotKeyID{Signature: carbonSignature, ID: id}
	var ref uintptr
	status := registerEventHotKey(uint32(code), macModifiers(h.Mods), hkid,
		getApplicationEventTarget(), 0, uintptr(unsafe.Pointer(&ref)))
	if status != 0 {
		carbonMu.Lock()
		delete(carbonHotkeys, id)
		carbonMu.Unlock()
		return nil, fmt.Errorf("shortcut: RegisterEventHotKey failed (OSStatus %d; grant Accessibility/Input Monitoring permission)", status)
	}
	var once sync.Once
	unregister := func() {
		once.Do(func() {
			unregisterEventHotKey(ref)
			carbonMu.Lock()
			delete(carbonHotkeys, id)
			carbonMu.Unlock()
		})
	}
	return unregister, nil
}
