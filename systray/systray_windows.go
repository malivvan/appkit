//go:build windows

package systray

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/malivvan/purego"
)

const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmNull          = 0x0000
	wmApp           = 0x8000
	wmCommand       = 0x0111
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmSettingChange = 0x001A
	wmContextMenu   = 0x007B

	trayCallbackMsg = wmApp + 1

	gwlpWndProc = -4

	nimAdd        = 0x00000000
	nimModify     = 0x00000001
	nimDelete     = 0x00000002
	nimSetVersion = 0x00000004

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	notifyIconVersion4 = 4

	idiApplication = 32512
	idcArrow       = 32512

	mfString    = 0x0000
	mfGrayed    = 0x0001
	mfChecked   = 0x0008
	mfPopup     = 0x0010
	mfSeparator = 0x0800

	tpmLeftAlign   = 0x0000
	tpmRightButton = 0x0002
	tpmNoNotify    = 0x0080
	tpmReturnCmd   = 0x0100

	lrDefaultColor = 0x00000000

	smCXSmIcon = 49
	smCYSmIcon = 50

	miiState       = 0x00000001
	mfsCheckedFlag = 0x00000008
	mfsDisabled    = 0x00000003
	byPosition     = 0x00000400
)

type point struct{ X, Y int32 }

type wndClassExW struct {
	cbSize        uint32
	_             uint32
	lpfnWndProc   uintptr
	_             int32
	_             int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	_             uintptr
	_             *uint16
	lpszClassName *uint16
	_             uintptr
}

type msgStruct struct{ _ [6]uintptr }

// notifyIconDataSize is the byte size of NOTIFYICONDATAW: 956 bytes on 32-bit
// Windows and 976 on 64-bit. The struct-size assertions below verify it.
const notifyIconDataSize = 956 + (unsafe.Sizeof(uintptr(0))-4)*5

type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	_                uint32
	_                uint32
	_                [256]uint16
	uVersion         uint32
	_                [64]uint16
	_                uint32
	_                [16]byte
	_                uintptr
}

var (
	_ [unsafe.Sizeof(notifyIconData{}) - notifyIconDataSize]byte
	_ [notifyIconDataSize - unsafe.Sizeof(notifyIconData{})]byte
)

type notifyIconIdentifier struct {
	cbSize uint32
	hWnd   uintptr
	uID    uint32
	_      [16]byte
}

type winRect struct{ left, top, right, bottom int32 }

type menuItemInfoW struct {
	cbSize uint32
	fMask  uint32
	fState uint32
	_      uint32
	_      uint32
	_      uintptr
	_      uintptr
	_      uintptr
	_      uintptr
	_      uintptr
	_      uint32
	_      uintptr
}

type cmdEntry struct {
	onClick  func()
	checkbox bool
	checked  bool
	hmenu    uintptr
	pos      uint32
}

type winMenuState struct {
	hwnd    uintptr
	hmenu   uintptr
	oldProc uintptr
	ids     []uint32
}

var (
	initOnce sync.Once
	initErr  error

	mu           sync.Mutex
	running      bool
	ownsLoop     bool
	trayHwnd     uintptr
	hMenu        uintptr
	nid          notifyIconData
	hicon        uintptr
	trayMenuIDs  []uint32
	trayClickFn  func()
	trayDblClick func()
	trayRightFn  func()
	tip          string

	cbMu sync.Mutex

	winMenuMu   sync.Mutex
	winMenus    = map[uintptr]*winMenuState{}
	winHandlers = map[uint32]*cmdEntry{}
	winItemID   atomic.Uint32

	trayWndProcCB  uintptr
	winProcCB      uintptr
	classNamePtr   *uint16
	menuOwnerClass *uint16
	menuOwnerHwnd  uintptr

	registerClassExW         func(*wndClassExW) uint16
	createWindowExW          func(exStyle uint32, className, windowName *uint16, style uint32, x, y, width, height int32, parent, menu, instance, param uintptr) uintptr
	defWindowProcW           func(hwnd, msg, wParam, lParam uintptr) uintptr
	getMessageW              func(msg *msgStruct, hwnd uintptr, filterMin, filterMax uint32) int32
	translateMessage         func(*msgStruct) int32
	dispatchMessageW         func(*msgStruct) uintptr
	postQuitMessage          func(exitCode int32)
	destroyWindow            func(hwnd uintptr) int32
	loadIconW                func(instance, name uintptr) uintptr
	loadCursorW              func(instance, name uintptr) uintptr
	getCursorPos             func(*point) int32
	setForegroundWindow      func(hwnd uintptr) int32
	trackPopupMenu           func(menu uintptr, flags uint32, x, y, reserved int32, hwnd, rect uintptr) int32
	createMenu               func() uintptr
	createPopupMenu          func() uintptr
	appendMenuW              func(menu uintptr, flags uint32, id uintptr, item *uint16) int32
	setWindowMenu            func(hwnd, menu uintptr) int32
	drawMenuBar              func(hwnd uintptr) int32
	destroyMenu              func(menu uintptr) int32
	getWindowLongPtrW        func(hwnd uintptr, index int32) uintptr
	setWindowLongPtrW        func(hwnd uintptr, index int32, newLong uintptr) uintptr
	callWindowProcW          func(prev, hwnd, msg, wParam, lParam uintptr) uintptr
	postMessageW             func(hwnd, msg, wParam, lParam uintptr) int32
	getModuleHandleW         func(name *uint16) uintptr
	shellNotifyIconW         func(msg uint32, data *notifyIconData) int32
	createIconFromResourceEx func(resource *byte, bytes uint32, isIcon int32, ver uint32, cx, cy int32, flags uint32) uintptr
	destroyIcon              func(icon uintptr) int32
	getSystemMetrics         func(index int32) int32
	setMenuItemInfoW         func(menu uintptr, item uintptr, byPosition int32, info *menuItemInfoW) int32
	shellNotifyIconGetRect   func(id *notifyIconIdentifier, rc *winRect) int32
)

func ensureInit() error {
	initOnce.Do(func() {
		user32, err := syscall.LoadLibrary("user32.dll")
		if err != nil {
			initErr = fmt.Errorf("systray: load user32.dll: %w", err)
			return
		}
		shell32, err := syscall.LoadLibrary("shell32.dll")
		if err != nil {
			initErr = fmt.Errorf("systray: load shell32.dll: %w", err)
			return
		}
		kernel32, err := syscall.LoadLibrary("kernel32.dll")
		if err != nil {
			initErr = fmt.Errorf("systray: load kernel32.dll: %w", err)
			return
		}

		reg := func(p any, lib syscall.Handle, name string) {
			if initErr != nil {
				return
			}
			addr, e := syscall.GetProcAddress(lib, name)
			if e != nil {
				initErr = fmt.Errorf("systray: resolve %s: %w", name, e)
				return
			}
			purego.RegisterFunc(p, addr)
		}
		reg(&registerClassExW, user32, "RegisterClassExW")
		reg(&createWindowExW, user32, "CreateWindowExW")
		reg(&defWindowProcW, user32, "DefWindowProcW")
		reg(&getMessageW, user32, "GetMessageW")
		reg(&translateMessage, user32, "TranslateMessage")
		reg(&dispatchMessageW, user32, "DispatchMessageW")
		reg(&postQuitMessage, user32, "PostQuitMessage")
		reg(&destroyWindow, user32, "DestroyWindow")
		reg(&loadIconW, user32, "LoadIconW")
		reg(&loadCursorW, user32, "LoadCursorW")
		reg(&getCursorPos, user32, "GetCursorPos")
		reg(&setForegroundWindow, user32, "SetForegroundWindow")
		reg(&trackPopupMenu, user32, "TrackPopupMenu")
		reg(&createMenu, user32, "CreateMenu")
		reg(&createPopupMenu, user32, "CreatePopupMenu")
		reg(&appendMenuW, user32, "AppendMenuW")
		reg(&setWindowMenu, user32, "SetMenu")
		reg(&drawMenuBar, user32, "DrawMenuBar")
		reg(&destroyMenu, user32, "DestroyMenu")
		reg(&getWindowLongPtrW, user32, "GetWindowLongPtrW")
		reg(&setWindowLongPtrW, user32, "SetWindowLongPtrW")
		reg(&callWindowProcW, user32, "CallWindowProcW")
		reg(&postMessageW, user32, "PostMessageW")
		reg(&setMenuItemInfoW, user32, "SetMenuItemInfoW")
		reg(&createIconFromResourceEx, user32, "CreateIconFromResourceEx")
		reg(&destroyIcon, user32, "DestroyIcon")
		reg(&getSystemMetrics, user32, "GetSystemMetrics")
		reg(&getModuleHandleW, kernel32, "GetModuleHandleW")
		reg(&shellNotifyIconW, shell32, "Shell_NotifyIconW")
		reg(&shellNotifyIconGetRect, shell32, "Shell_NotifyIconGetRect")
		if initErr != nil {
			return
		}

		trayWndProcCB = purego.NewCallback(trayWndProc)
		winProcCB = purego.NewCallback(winMenuWndProc)
		classNamePtr = utf16Ptr("NativeSystrayWindow")
		menuOwnerClass = utf16Ptr("NativeMenuWindow")
		hInst := getModuleHandleW(nil)
		registerClass := func(name *uint16, proc uintptr, icon uintptr) bool {
			wc := wndClassExW{
				lpfnWndProc:   proc,
				hInstance:     hInst,
				hIcon:         icon,
				hCursor:       loadCursorW(0, idcArrow),
				lpszClassName: name,
			}
			wc.cbSize = uint32(unsafe.Sizeof(wc))
			return registerClassExW(&wc) != 0
		}
		if !registerClass(classNamePtr, trayWndProcCB, loadIconW(0, idiApplication)) {
			initErr = errors.New("systray: RegisterClassExW failed")
			return
		}
		if !registerClass(menuOwnerClass, winProcCB, 0) {
			initErr = errors.New("systray: RegisterClassExW (menu owner) failed")
		}
	})
	return initErr
}

func registerWinHandler(e *cmdEntry) uint32 {
	id := winItemID.Add(1)
	winMenuMu.Lock()
	winHandlers[id] = e
	winMenuMu.Unlock()
	return id
}

func unregisterWinIDs(ids []uint32) {
	if len(ids) == 0 {
		return
	}
	winMenuMu.Lock()
	for _, id := range ids {
		delete(winHandlers, id)
	}
	winMenuMu.Unlock()
}

func activateWinEntry(id uint32) {
	winMenuMu.Lock()
	e := winHandlers[id]
	if e == nil {
		winMenuMu.Unlock()
		return
	}
	onClick := e.onClick
	checkbox := e.checkbox
	hmenu := e.hmenu
	pos := e.pos
	checked := e.checked
	if checkbox {
		e.checked = !e.checked
		checked = e.checked
	}
	winMenuMu.Unlock()
	if checkbox {
		setItemChecked(hmenu, pos, checked)
	}
	if onClick != nil {
		onClick()
	}
}

func setItemChecked(hmenu uintptr, pos uint32, checked bool) {
	if hmenu == 0 {
		return
	}
	mii := menuItemInfoW{cbSize: uint32(unsafe.Sizeof(menuItemInfoW{}))}
	mii.fMask = miiState
	if checked {
		mii.fState = mfsCheckedFlag
	}
	setMenuItemInfoW(hmenu, uintptr(pos), byPosition, &mii)
}

// buildWinMenu builds a native menu (root menu bar when root is true, popup
// menu otherwise) and records the handler IDs in ids.
func buildWinMenu(root bool, items []Item, ids *[]uint32) (uintptr, error) {
	var hmenu uintptr
	if root {
		hmenu = createMenu()
	} else {
		hmenu = createPopupMenu()
	}
	if hmenu == 0 {
		return 0, errors.New("systray: CreateMenu/CreatePopupMenu failed")
	}
	pos := uint32(0)
	for _, it := range items {
		if it.Separator {
			appendMenuW(hmenu, mfSeparator, 0, nil)
			pos++
			continue
		}
		if len(it.Submenu) > 0 {
			sub, err := buildWinMenu(false, it.Submenu, ids)
			if err != nil {
				destroyMenu(hmenu)
				return 0, err
			}
			flags := uint32(mfString | mfPopup)
			if it.Disabled {
				flags |= mfGrayed
			}
			appendMenuW(hmenu, flags, sub, utf16Ptr(it.Label))
			pos++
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
		if it.OnClick != nil || it.Checkbox {
			hid := registerWinHandler(&cmdEntry{
				onClick:  it.OnClick,
				checkbox: it.Checkbox,
				checked:  it.Checked,
				hmenu:    hmenu,
				pos:      pos,
			})
			if ids != nil {
				*ids = append(*ids, hid)
			}
			id = uintptr(hid)
		}
		appendMenuW(hmenu, flags, id, utf16Ptr(text))
		pos++
	}
	return hmenu, nil
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam unsafe.Pointer) uintptr {
	switch msg {
	case trayCallbackMsg:
		ev := uintptr(lParam) & 0xFFFF
		cbMu.Lock()
		left := trayClickFn
		dbl := trayDblClick
		right := trayRightFn
		cbMu.Unlock()
		switch ev {
		case wmLButtonUp:
			if left != nil {
				left()
			}
		case wmLButtonDblClk:
			if dbl != nil {
				dbl()
			}
		case wmRButtonUp:
			if right != nil {
				right()
			}
			showSystrayMenu(hwnd)
		case wmContextMenu:
			showSystrayMenu(hwnd)
		}
		return 0
	case wmClose:
		destroyWindow(hwnd)
		return 0
	case wmDestroy:
		mu.Lock()
		own := ownsLoop
		mu.Unlock()
		freeSystrayResources()
		if own {
			postQuitMessage(0)
		}
		return 0
	}
	return defWindowProcW(hwnd, uintptr(msg), uintptr(wParam), uintptr(lParam))
}

func winMenuWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	if msg == wmCommand {
		id := uint32(wparam & 0xFFFF)
		if id != 0 {
			winMenuMu.Lock()
			_, ok := winHandlers[id]
			winMenuMu.Unlock()
			if ok {
				activateWinEntry(id)
				return 0
			}
		}
	}
	winMenuMu.Lock()
	st := winMenus[hwnd]
	winMenuMu.Unlock()
	if st != nil && st.oldProc != 0 {
		return callWindowProcW(st.oldProc, hwnd, msg, wparam, lparam)
	}
	return defWindowProcW(hwnd, msg, wparam, lparam)
}

func showSystrayMenu(hwnd uintptr) {
	mu.Lock()
	menu := hMenu
	mu.Unlock()
	if menu == 0 {
		return
	}
	var pt point
	getCursorPos(&pt)
	setForegroundWindow(hwnd)
	cmd := trackPopupMenu(menu, tpmLeftAlign|tpmRightButton|tpmReturnCmd|tpmNoNotify, pt.X, pt.Y, 0, hwnd, 0)
	postMessageW(hwnd, wmNull, 0, 0)
	if cmd <= 0 {
		return
	}
	activateWinEntry(uint32(cmd))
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

	hInst := getModuleHandleW(nil)
	hwnd := createWindowExW(0, classNamePtr, utf16Ptr("native tray"), 0, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwnd == 0 {
		mu.Lock()
		running = false
		mu.Unlock()
		return errors.New("systray: CreateWindowExW failed")
	}

	var menuIDs []uint32
	hmenu := uintptr(0)
	if len(cfg.Items) > 0 {
		hmenu, err = buildWinMenu(false, cfg.Items, &menuIDs)
		if err != nil {
			unregisterWinIDs(menuIDs)
			destroyWindow(hwnd)
			mu.Lock()
			running = false
			mu.Unlock()
			return err
		}
	}

	mu.Lock()
	trayClickFn = cfg.OnClick
	trayDblClick = cfg.OnDoubleClick
	trayRightFn = cfg.OnRightClick
	tip = cfg.Tooltip
	if tip == "" {
		tip = cfg.Title
	}
	mu.Unlock()

	hic := uintptr(0)
	if len(icon) > 0 {
		hic, err = hiconFromPNG(icon)
		if err != nil {
			hic = 0
		}
	}
	if hic == 0 {
		hic = loadIconW(0, idiApplication)
	}

	n := notifyIconData{}
	n.cbSize = uint32(unsafe.Sizeof(n))
	n.hWnd = hwnd
	n.uID = 1
	n.uFlags = nifMessage | nifIcon | nifTip
	n.uCallbackMessage = trayCallbackMsg
	n.hIcon = hic
	setTooltip(&n, tip)
	shellNotifyIconW(nimAdd, &n)

	nv := n
	nv.uFlags = 0
	nv.uVersion = notifyIconVersion4
	shellNotifyIconW(nimSetVersion, &nv)

	mu.Lock()
	trayHwnd = hwnd
	hMenu = hmenu
	trayMenuIDs = menuIDs
	hicon = hic
	nid = n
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

	var msg msgStruct
	for {
		r := getMessageW(&msg, 0, 0, 0)
		if r == 0 || r == -1 {
			break
		}
		translateMessage(&msg)
		dispatchMessageW(&msg)
	}

	detachSystray()
	return nil
}

func freeSystrayResources() {
	mu.Lock()
	if hicon != 0 {
		destroyIcon(hicon)
		hicon = 0
	}
	if hMenu != 0 {
		destroyMenu(hMenu)
		hMenu = 0
	}
	ids := trayMenuIDs
	trayMenuIDs = nil
	trayHwnd = 0
	mu.Unlock()
	unregisterWinIDs(ids)
}

func detachSystray() {
	mu.Lock()
	h := trayHwnd
	r := running
	mu.Unlock()
	if !r || h == 0 {
		return
	}
	shellNotifyIconW(nimDelete, &nid)
	destroyWindow(h)

	mu.Lock()
	running = false
	ownsLoop = false
	trayClickFn = nil
	trayDblClick = nil
	trayRightFn = nil
	ids := trayMenuIDs
	trayMenuIDs = nil
	mu.Unlock()
	unregisterWinIDs(ids)
}

func stop() {
	mu.Lock()
	h := trayHwnd
	r := running
	own := ownsLoop
	mu.Unlock()
	if !r || h == 0 {
		return
	}
	if own {
		postMessageW(h, wmClose, 0, 0)
		return
	}
	detachSystray()
}

func remove() { detachSystray() }

func hiconFromPNG(png []byte) (uintptr, error) {
	if len(png) == 0 {
		return 0, errors.New("systray: empty PNG data")
	}
	cx := getSystemMetrics(smCXSmIcon)
	cy := getSystemMetrics(smCYSmIcon)
	if cx == 0 {
		cx = 16
	}
	if cy == 0 {
		cy = 16
	}
	h := createIconFromResourceEx(&png[0], uint32(len(png)), 1, 0x00030000, cx, cy, lrDefaultColor)
	if h == 0 {
		return 0, fmt.Errorf("systray: CreateIconFromResourceEx failed for %d-byte PNG", len(png))
	}
	return h, nil
}

func setTooltip(n *notifyIconData, s string) {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	m := len(u)
	if m > len(n.szTip) {
		m = len(n.szTip)
	}
	copy(n.szTip[:m], u[:m])
	n.szTip[len(n.szTip)-1] = 0
}

func utf16Ptr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		empty, _ := syscall.UTF16PtrFromString("")
		return empty
	}
	return p
}

func bounds() (x, y, w, h int) {
	mu.Lock()
	hw := trayHwnd
	mu.Unlock()
	if hw == 0 {
		return 0, 0, 0, 0
	}
	id := notifyIconIdentifier{
		cbSize: uint32(unsafe.Sizeof(notifyIconIdentifier{})),
		hWnd:   hw,
		uID:    1,
	}
	var rc winRect
	if shellNotifyIconGetRect(&id, &rc) != 0 {
		return 0, 0, 0, 0
	}
	return int(rc.left), int(rc.top), int(rc.right - rc.left), int(rc.bottom - rc.top)
}

// --- Native application menus and context menus -----------------------------

func setMenu(id string, items []Item) error {
	return errors.New("systray: on Windows use systray.AttachMenu(hwnd, items) with the window handle from View.Window")
}

func attachMenu(handle unsafe.Pointer, items []Item) error {
	hwnd := uintptr(handle)
	if hwnd == 0 {
		return errors.New("systray: AttachMenu requires a non-zero window handle (HWND)")
	}
	if err := ensureInit(); err != nil {
		return err
	}
	var ids []uint32
	hmenu, err := buildWinMenu(true, items, &ids)
	if err != nil {
		unregisterWinIDs(ids)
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
		oldProc = getWindowLongPtrW(hwnd, gwlpWndProc)
		if oldProc == 0 {
			destroyMenu(hmenu)
			unregisterWinIDs(ids)
			return fmt.Errorf("systray: GetWindowLongPtrW failed for hwnd %#x", hwnd)
		}
		if setWindowLongPtrW(hwnd, gwlpWndProc, winProcCB) == 0 {
			destroyMenu(hmenu)
			unregisterWinIDs(ids)
			return fmt.Errorf("systray: SetWindowLongPtrW failed for hwnd %#x", hwnd)
		}
	}
	setWindowMenu(hwnd, hmenu)
	drawMenuBar(hwnd)
	winMenuMu.Lock()
	winMenus[hwnd] = &winMenuState{hwnd: hwnd, hmenu: hmenu, oldProc: oldProc, ids: ids}
	winMenuMu.Unlock()
	if prev != nil && prev.hmenu != 0 {
		destroyMenu(prev.hmenu)
	}
	if prev != nil {
		unregisterWinIDs(prev.ids)
	}
	return nil
}

func removeMenu() {
	winMenuMu.Lock()
	states := make([]*winMenuState, 0, len(winMenus))
	for _, s := range winMenus {
		states = append(states, s)
	}
	winMenus = map[uintptr]*winMenuState{}
	winMenuMu.Unlock()
	if len(states) == 0 {
		return
	}
	if setWindowMenu == nil {
		return
	}
	for _, s := range states {
		setWindowMenu(s.hwnd, 0)
		if s.oldProc != 0 {
			setWindowLongPtrW(s.hwnd, gwlpWndProc, s.oldProc)
		}
		drawMenuBar(s.hwnd)
		destroyMenu(s.hmenu)
		unregisterWinIDs(s.ids)
	}
}

func menuOwnerWindow() (uintptr, error) {
	winMenuMu.Lock()
	hwnd := menuOwnerHwnd
	winMenuMu.Unlock()
	if hwnd != 0 {
		return hwnd, nil
	}
	hInst := getModuleHandleW(nil)
	hwnd = createWindowExW(0, menuOwnerClass, utf16Ptr("systray menu"), 0, 0, 0, 0, 0, 0, 0, hInst, 0)
	if hwnd == 0 {
		return 0, errors.New("systray: CreateWindowExW failed for context menu owner")
	}
	winMenuMu.Lock()
	menuOwnerHwnd = hwnd
	winMenuMu.Unlock()
	return hwnd, nil
}

func showContextMenu(items []Item, x, y int) error {
	if err := ensureInit(); err != nil {
		return err
	}
	owner, err := menuOwnerWindow()
	if err != nil {
		return err
	}
	var ids []uint32
	menu, err := buildWinMenu(false, items, &ids)
	if err != nil {
		unregisterWinIDs(ids)
		return err
	}
	defer func() {
		destroyMenu(menu)
		unregisterWinIDs(ids)
	}()

	pt := point{X: int32(x), Y: int32(y)}
	if x < 0 || y < 0 {
		getCursorPos(&pt)
	}
	setForegroundWindow(owner)
	cmd := trackPopupMenu(menu, tpmLeftAlign|tpmRightButton|tpmReturnCmd|tpmNoNotify, pt.X, pt.Y, 0, owner, 0)
	postMessageW(owner, wmNull, 0, 0)
	if cmd > 0 {
		activateWinEntry(uint32(cmd))
	}
	return nil
}
