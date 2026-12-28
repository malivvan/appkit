//go:build darwin && !android

package systray

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/malivvan/purego"
	"github.com/malivvan/purego/objc"
)

const (
	targetClassName       = "NativeSystrayTarget"
	menuDelegateClassName = "AppkitMenuDelegate"

	nsApplicationActivationPolicyAccessory = 1
	nsEventTypeApplicationDefined          = 15
	nsVariableStatusItemLength             = -1.0
	statusIconSize                         = 18

	nsCommandKeyMask = 1 << 20
	nsShiftKeyMask   = 1 << 17
	nsControlKeyMask = 1 << 18
	nsAltKeyMask     = 1 << 19
)

type cgPoint struct{ X, Y float64 }

type cgSize struct{ Width, Height float64 }

type cgRect struct {
	Origin cgPoint
	Size   cgSize
}

type menuEntry struct {
	item     Item
	onClick  func()
	checkbox bool
	checked  bool
}

var (
	mu           sync.Mutex
	running      bool
	ownsLoop     bool
	trayClickFn  func()
	trayTarget   objc.ID
	trayItem     objc.ID
	trayMenuTags []int32

	menuMu       sync.Mutex
	menuDelegate objc.ID
	menuHandlers = map[int32]*menuEntry{}
	appMenuTags  []int32
	nextMenuTag  atomic.Int32

	initOnce sync.Once
	initErr  error
	selCache sync.Map
)

func sel(name string) objc.SEL {
	v, ok := selCache.Load(name)
	if ok {
		return v.(objc.SEL)
	}
	s := objc.RegisterName(name)
	selCache.Store(name, s)
	return s
}

func class(name string) objc.ID {
	c := objc.GetClass(name)
	if c == 0 {
		panic(fmt.Sprintf("systray: objc class %q not found", name))
	}
	return objc.ID(c)
}

func nsstr(s string) objc.ID {
	return class("NSString").Send(sel("stringWithUTF8String:"), s)
}

func ensureInit() error {
	initOnce.Do(func() {
		for _, fw := range []string{
			"/System/Library/Frameworks/Foundation.framework/Foundation",
			"/System/Library/Frameworks/AppKit.framework/AppKit",
		} {
			_, err := purego.Dlopen(fw, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
			if err != nil {
				initErr = fmt.Errorf("systray: load %s: %w", fw, err)
				return
			}
		}
		_, err := objc.RegisterClass(
			targetClassName, objc.GetClass("NSObject"), nil, nil,
			[]objc.MethodDef{
				{
					Cmd: sel("trayClicked:"),
					Fn: func(_self objc.ID, _cmd objc.SEL, _sender objc.ID) {
						mu.Lock()
						fn := trayClickFn
						mu.Unlock()
						if fn != nil {
							fn()
						}
					},
				},
				{
					Cmd: sel("trayStop"),
					Fn: func(_self objc.ID, _cmd objc.SEL) {
						detachSystray()
						mu.Lock()
						own := ownsLoop
						mu.Unlock()
						if own {
							haltRunLoop()
						}
					},
				},
			})
		if err != nil {
			initErr = fmt.Errorf("systray: register target class: %w", err)
		}
	})
	return initErr
}

func newMenuTag() int32 { return nextMenuTag.Add(1) }

func registerMenuEntry(it Item, checked bool) int32 {
	tag := newMenuTag()
	menuMu.Lock()
	menuHandlers[tag] = &menuEntry{
		item:     it,
		onClick:  it.OnClick,
		checkbox: it.Checkbox,
		checked:  checked,
	}
	menuMu.Unlock()
	return tag
}

func unregisterMenuTags(tags []int32) {
	if len(tags) == 0 {
		return
	}
	menuMu.Lock()
	for _, tag := range tags {
		delete(menuHandlers, tag)
	}
	menuMu.Unlock()
}

func handleMenuItemClicked(sender objc.ID) {
	tag := int32(objc.Send[int](sender, sel("tag")))
	menuMu.Lock()
	entry := menuHandlers[tag]
	if entry == nil || entry.item.Disabled {
		menuMu.Unlock()
		return
	}
	onClick := entry.onClick
	if entry.checkbox {
		entry.checked = !entry.checked
		state := 0
		if entry.checked {
			state = 1
		}
		sender.Send(sel("setState:"), state)
	}
	menuMu.Unlock()
	if onClick != nil {
		onClick()
	}
}

func ensureMenuDelegate() (objc.ID, error) {
	menuMu.Lock()
	defer menuMu.Unlock()
	if menuDelegate != 0 {
		return menuDelegate, nil
	}
	cls, err := objc.RegisterClass(menuDelegateClassName, objc.GetClass("NSObject"), nil, nil,
		[]objc.MethodDef{{
			Cmd: sel("menuItemClicked:"),
			Fn: func(_self objc.ID, _cmd objc.SEL, sender objc.ID) {
				handleMenuItemClicked(sender)
			},
		}})
	if err != nil {
		return 0, fmt.Errorf("systray: register menu delegate class: %w", err)
	}
	menuDelegate = objc.ID(cls).Send(sel("alloc")).Send(sel("init"))
	return menuDelegate, nil
}

// buildNSMenu constructs an NSMenu from items, recording handler tags in tags
// so callers can release them when the menu is torn down.
func buildNSMenu(items []Item, tags *[]int32) (objc.ID, error) {
	delegate, err := ensureMenuDelegate()
	if err != nil {
		return 0, err
	}
	menu := class("NSMenu").Send(sel("alloc")).Send(sel("init"))
	menu.Send(sel("setAutoenablesItems:"), false)

	menuItemClass := class("NSMenuItem")
	for _, it := range items {
		if it.Separator {
			menu.Send(sel("addItem:"), menuItemClass.Send(sel("separatorItem")))
			continue
		}
		acc, hasAcc := parseAccelerator(it.Key)
		keyEq := ""
		if hasAcc && len(acc.Key) == 1 {
			keyEq = strings.ToLower(acc.Key)
		}
		leafAction := len(it.Submenu) == 0 && (it.OnClick != nil || it.Checkbox)
		action := objc.SEL(0)
		if leafAction {
			action = sel("menuItemClicked:")
		}
		item := menuItemClass.Send(sel("alloc")).
			Send(sel("initWithTitle:action:keyEquivalent:"), nsstr(it.Label), action, nsstr(keyEq))
		if leafAction {
			tag := registerMenuEntry(it, it.Checked)
			if tags != nil {
				*tags = append(*tags, tag)
			}
			item.Send(sel("setTarget:"), delegate)
			item.Send(sel("setTag:"), int(tag))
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
				item.Send(sel("setKeyEquivalentModifierMask:"), mask)
			}
		}
		item.Send(sel("setEnabled:"), !it.Disabled)
		if it.Checked {
			item.Send(sel("setState:"), 1)
		}
		if len(it.Icon) > 0 {
			if img := imageFromPNG(it.Icon, 16); img != 0 {
				item.Send(sel("setImage:"), img)
				img.Send(sel("release"))
			}
		}
		if len(it.Submenu) > 0 {
			sub, err := buildNSMenu(it.Submenu, tags)
			if err != nil {
				return 0, err
			}
			item.Send(sel("setSubmenu:"), sub)
		}
		menu.Send(sel("addItem:"), item)
		item.Send(sel("release"))
	}
	return menu, nil
}

// withAutoreleasePool runs f inside a temporary NSAutoreleasePool so objc
// objects created during menu construction do not leak or warn when the menu
// is built off the main thread.
func withAutoreleasePool(f func()) {
	pool := class("NSAutoreleasePool").Send(sel("alloc")).Send(sel("init"))
	defer pool.Send(sel("drain"))
	f()
}

func set(id string, icon []byte, cfg Config) error {
	mu.Lock()
	if running {
		mu.Unlock()
		return ErrAlreadyRunning
	}
	err := ensureInit()
	if err != nil {
		mu.Unlock()
		return err
	}
	running = true
	ownsLoop = false
	mu.Unlock()

	app := class("NSApplication").Send(sel("sharedApplication"))
	app.Send(sel("setActivationPolicy:"), nsApplicationActivationPolicyAccessory)
	app.Send(sel("finishLaunching"))

	target := class(targetClassName).Send(sel("alloc")).Send(sel("init"))
	target.Send(sel("retain"))

	bar := class("NSStatusBar").Send(sel("systemStatusBar"))
	item := bar.Send(sel("statusItemWithLength:"), float64(nsVariableStatusItemLength))
	item.Send(sel("retain"))

	btn := item.Send(sel("button"))
	applyStatusButton(btn, icon, cfg)
	if btn != 0 {
		btn.Send(sel("setTarget:"), target)
		btn.Send(sel("setAction:"), sel("trayClicked:"))
	}

	var tags []int32
	if len(cfg.Items) > 0 {
		var nsMenu objc.ID
		var buildErr error
		withAutoreleasePool(func() { nsMenu, buildErr = buildNSMenu(cfg.Items, &tags) })
		if buildErr != nil {
			target.Send(sel("release"))
			bar.Send(sel("removeStatusItem:"), item)
			item.Send(sel("release"))
			mu.Lock()
			running = false
			mu.Unlock()
			return buildErr
		}
		if nsMenu != 0 {
			item.Send(sel("setMenu:"), nsMenu)
		}
	}

	mu.Lock()
	trayTarget = target
	trayItem = item
	trayClickFn = cfg.OnClick
	trayMenuTags = tags
	mu.Unlock()
	return nil
}

func run(id string, icon []byte, cfg Config) error {
	if err := set(id, icon, cfg); err != nil {
		return err
	}
	mu.Lock()
	ownsLoop = true
	mu.Unlock()

	runtime.LockOSThread()

	app := class("NSApplication").Send(sel("sharedApplication"))
	app.Send(sel("run"))

	detachSystray()
	return nil
}

func detachSystray() {
	mu.Lock()
	t := trayTarget
	it := trayItem
	r := running
	tags := trayMenuTags
	mu.Unlock()
	if !r || t == 0 {
		return
	}
	bar := class("NSStatusBar").Send(sel("systemStatusBar"))
	if it != 0 {
		bar.Send(sel("removeStatusItem:"), it)
		it.Send(sel("release"))
	}
	t.Send(sel("release"))

	mu.Lock()
	running = false
	ownsLoop = false
	trayTarget = 0
	trayItem = 0
	trayClickFn = nil
	trayMenuTags = nil
	mu.Unlock()
	unregisterMenuTags(tags)
}

func applyStatusButton(button objc.ID, icon []byte, cfg Config) {
	if button == 0 {
		return
	}
	if len(icon) > 0 {
		if img := imageFromPNG(icon, statusIconSize); img != 0 {
			button.Send(sel("setImage:"), img)
			img.Send(sel("release"))
		}
	}
	switch {
	case cfg.Title != "":
		button.Send(sel("setTitle:"), nsstr(cfg.Title))
	case len(icon) == 0:
		button.Send(sel("setTitle:"), nsstr("●"))
	}
	if cfg.Tooltip != "" {
		button.Send(sel("setToolTip:"), nsstr(cfg.Tooltip))
	}
}

func imageFromPNG(png []byte, side float64) objc.ID {
	data := class("NSData").Send(sel("dataWithBytes:length:"),
		unsafe.Pointer(&png[0]), uint(len(png)))
	img := class("NSImage").Send(sel("alloc")).Send(sel("initWithData:"), data)
	if img == 0 {
		return 0
	}
	img.Send(sel("setSize:"), cgSize{side, side})
	return img
}

func haltRunLoop() {
	app := class("NSApplication").Send(sel("sharedApplication"))
	app.Send(sel("stop:"), objc.ID(0))
	event := class("NSEvent").Send(
		sel("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:"),
		nsEventTypeApplicationDefined, cgPoint{0, 0}, uint(0), float64(0), 0, objc.ID(0), int16(0), 0, 0)
	app.Send(sel("postEvent:atStart:"), event, true)
}

func stop() {
	mu.Lock()
	t := trayTarget
	r := running
	mu.Unlock()
	if !r || t == 0 {
		return
	}
	t.Send(sel("performSelectorOnMainThread:withObject:waitUntilDone:"), sel("trayStop"), objc.ID(0), false)
}

func remove() {
	mu.Lock()
	t := trayTarget
	r := running
	mu.Unlock()
	if !r || t == 0 {
		return
	}
	t.Send(sel("performSelectorOnMainThread:withObject:waitUntilDone:"), sel("trayStop"), objc.ID(0), true)
}

func bounds() (x, y, w, h int) { return 0, 0, 0, 0 }

// --- Native application menus and context menus -----------------------------

func setMenu(id string, items []Item) error {
	if err := ensureInit(); err != nil {
		return err
	}
	var err error
	withAutoreleasePool(func() { err = setMenuPooled(items) })
	return err
}

func setMenuPooled(items []Item) error {
	var tags []int32
	mainMenu, err := buildNSMenu(items, &tags)
	if err != nil {
		return err
	}
	nsApp := class("NSApplication").Send(sel("sharedApplication"))
	nsApp.Send(sel("setMainMenu:"), mainMenu)

	menuMu.Lock()
	old := appMenuTags
	appMenuTags = tags
	menuMu.Unlock()
	unregisterMenuTags(old)
	return nil
}

func attachMenu(handle unsafe.Pointer, items []Item) error {
	// macOS has a single global menu bar; the window handle is ignored.
	return setMenu("", items)
}

func removeMenu() {
	if err := ensureInit(); err != nil {
		return
	}
	withAutoreleasePool(func() {
		nsApp := class("NSApplication").Send(sel("sharedApplication"))
		nsApp.Send(sel("setMainMenu:"), objc.ID(0))
	})
	menuMu.Lock()
	old := appMenuTags
	appMenuTags = nil
	menuMu.Unlock()
	unregisterMenuTags(old)
}

func showContextMenu(items []Item, x, y int) error {
	if err := ensureInit(); err != nil {
		return err
	}
	var err error
	withAutoreleasePool(func() {
		var tags []int32
		menu, buildErr := buildNSMenu(items, &tags)
		if buildErr != nil {
			err = buildErr
			return
		}
		defer unregisterMenuTags(tags)

		var loc cgPoint
		if x < 0 || y < 0 {
			loc = objc.Send[cgPoint](class("NSEvent"), sel("mouseLocation"))
		} else {
			loc = cocoaScreenPoint(x, y)
		}
		// A nil item positions the menu's upper-left corner; a nil view makes
		// the location screen coordinates.
		menu.Send(sel("popUpMenuPositioningItem:atLocation:inView:"), objc.ID(0), loc, objc.ID(0))
	})
	return err
}

// cocoaScreenPoint converts a top-left-origin screen point to Cocoa's
// bottom-left-origin screen coordinates.
func cocoaScreenPoint(x, y int) cgPoint {
	screen := class("NSScreen").Send(sel("mainScreen"))
	if screen == 0 {
		return cgPoint{X: float64(x), Y: float64(y)}
	}
	frame := objc.Send[cgRect](screen, sel("frame"))
	return cgPoint{X: float64(x), Y: frame.Size.Height - float64(y)}
}
