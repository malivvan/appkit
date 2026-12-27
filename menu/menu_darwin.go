//go:build darwin && !android

package menu

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/malivvan/purego/objc"
)

const (
	nsCommandKeyMask = 1 << 20
	nsShiftKeyMask   = 1 << 17
	nsControlKeyMask = 1 << 18
	nsAltKeyMask     = 1 << 19
)

var (
	menuSelCache sync.Map
	menuMu       sync.Mutex
	menuDelegate objc.ID
	menuHandlers = map[int32]func(){}

	nextItemID atomic.Int32
)

func newItemID() int32 { return nextItemID.Add(1) }

func menuSel(name string) objc.SEL {
	if v, ok := menuSelCache.Load(name); ok {
		return v.(objc.SEL)
	}
	s := objc.RegisterName(name)
	menuSelCache.Store(name, s)
	return s
}

func nsString(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(menuSel("stringWithUTF8String:"), s)
}

func ensureMenuDelegate() (objc.ID, error) {
	menuMu.Lock()
	defer menuMu.Unlock()
	if menuDelegate != 0 {
		return menuDelegate, nil
	}
	cls, err := objc.RegisterClass("AppkitMenuDelegate", objc.GetClass("NSObject"), nil, nil,
		[]objc.MethodDef{{
			Cmd: menuSel("menuItemClicked:"),
			Fn: func(self objc.ID, _cmd objc.SEL, sender objc.ID) {
				tag := objc.Send[int](sender, menuSel("tag"))
				menuMu.Lock()
				fn := menuHandlers[int32(tag)]
				menuMu.Unlock()
				if fn != nil {
					fn()
				}
			},
		}})
	if err != nil {
		return 0, fmt.Errorf("menu: register delegate class: %w", err)
	}
	menuDelegate = objc.ID(cls).Send(menuSel("alloc")).Send(menuSel("init"))
	return menuDelegate, nil
}

func registerMenuHandler(id int32, fn func()) {
	menuMu.Lock()
	menuHandlers[id] = fn
	menuMu.Unlock()
}

// buildMenu constructs an NSMenu from items.
func buildMenu(items []Item) (objc.ID, error) {
	delegate, err := ensureMenuDelegate()
	if err != nil {
		return 0, err
	}
	menu := objc.ID(objc.GetClass("NSMenu")).Send(menuSel("alloc")).Send(menuSel("init"))
	menu.Send(menuSel("setAutoenablesItems:"), false)

	menuItemClass := objc.GetClass("NSMenuItem")
	for _, it := range items {
		if it.Separator {
			sep := objc.ID(menuItemClass).Send(menuSel("separatorItem"))
			menu.Send(menuSel("addItem:"), sep)
			continue
		}
		acc, hasAcc := parseAccelerator(it.Key)
		keyEq := ""
		if hasAcc && len(acc.Key) == 1 {
			keyEq = strings.ToLower(acc.Key)
		}
		action := objc.SEL(0)
		if it.OnClick != nil {
			action = menuSel("menuItemClicked:")
		}
		item := objc.ID(menuItemClass).Send(menuSel("alloc")).
			Send(menuSel("initWithTitle:action:keyEquivalent:"), nsString(it.Label), action, nsString(keyEq))
		if it.OnClick != nil {
			tag := newItemID()
			registerMenuHandler(tag, it.OnClick)
			item.Send(menuSel("setTarget:"), delegate)
			item.Send(menuSel("setTag:"), int(tag))
		}
		if hasAcc {
			var mask uintptr
			if acc.Super {
				mask |= nsCommandKeyMask
			}
			if acc.Shift {
				mask |= nsShiftKeyMask
			}
			if acc.Alt {
				mask |= nsAltKeyMask
			}
			if acc.Ctrl {
				mask |= nsControlKeyMask
			}
			if keyEq != "" && mask != 0 {
				item.Send(menuSel("setKeyEquivalentModifierMask:"), mask)
			}
		}
		item.Send(menuSel("setEnabled:"), !it.Disabled)
		if it.Checked {
			item.Send(menuSel("setState:"), int(1))
		}
		if len(it.Submenu) > 0 {
			sub, err := buildMenu(it.Submenu)
			if err != nil {
				return 0, err
			}
			item.Send(menuSel("setSubmenu:"), sub)
		}
		menu.Send(menuSel("addItem:"), item)
	}
	return menu, nil
}

func setNative(id string, items []Item) error {
	var err error
	withAutoreleasePool(func() { err = setNativePooled(id, items) })
	return err
}

func setNativePooled(id string, items []Item) error {
	mainMenu, err := buildMenu(items)
	if err != nil {
		return err
	}
	nsApp := objc.ID(objc.GetClass("NSApplication")).Send(menuSel("sharedApplication"))
	nsApp.Send(menuSel("setMainMenu:"), mainMenu)
	return nil
}

// withAutoreleasePool runs f inside a temporary NSAutoreleasePool so objc
// objects created during menu construction do not leak or warn when the menu
// is built off the main thread.
func withAutoreleasePool(f func()) {
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(menuSel("alloc")).Send(menuSel("init"))
	defer pool.Send(menuSel("drain"))
	f()
}

func attachNative(handle unsafe.Pointer, items []Item) error {
	// macOS has a single global menu bar; the window handle is ignored.
	return setNative("", items)
}

func removeNative() {
	withAutoreleasePool(func() {
		nsApp := objc.ID(objc.GetClass("NSApplication")).Send(menuSel("sharedApplication"))
		nsApp.Send(menuSel("setMainMenu:"), objc.ID(0))
	})
	menuMu.Lock()
	menuHandlers = map[int32]func(){}
	menuMu.Unlock()
}
