//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

func setVar[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func syncIdleStub(t *testing.T) {
	t.Helper()
	setVar(t, &gIdleAddFull, func(priority int, fn, data, notify uintptr) uint32 {
		dispatchMu.Lock()
		f := dispatchMap[data]
		delete(dispatchMap, data)
		dispatchMu.Unlock()
		if f != nil {
			f()
		}
		return 0
	})
}

func TestUnixDispatchRegistryAndStrings(t *testing.T) {
	syncIdleStub(t)
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool { return false })

	w := &webview{}
	id := registerEngine(w)
	if id == 0 || lookupEngine(id) != w {
		t.Fatalf("registerEngine/lookupEngine failed (id=%d)", id)
	}
	unregisterEngine(id)
	if lookupEngine(id) != nil {
		t.Fatal("unregisterEngine left the engine registered")
	}

	ran := false
	dispatchMain(func() { ran = true })
	if !ran {
		t.Fatal("dispatchMain did not run the callback")
	}
	ran = false
	performOnMain(func() { ran = true })
	if !ran {
		t.Fatal("performOnMain (owner) did not run inline")
	}
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return false })
	ran = false
	performOnMain(func() { ran = true })
	if !ran {
		t.Fatal("performOnMain (worker) did not run the dispatched callback")
	}

	if cString(0) != "" {
		t.Fatal("cString(0) must be empty")
	}
	buf := []byte("hello\x00")
	if got := cString(uintptr(unsafe.Pointer(&buf[0]))); got != "hello" {
		t.Fatalf("cString = %q, want hello", got)
	}
	runtime.KeepAlive(buf)
}

func TestUnixGtkWrappers(t *testing.T) {
	setVar(t, &gtk4, true)
	setVar(t, &gtkInitCheck0, func() bool { return true })
	setVar(t, &gtkWindowNew0, func() uintptr { return 11 })
	setVar(t, &webkitRegisterHandler3, func(manager uintptr, name string, world uintptr) {})
	setVar(t, &jscValueToString, func(value uintptr) uintptr {
		b := []byte("val\x00")
		return uintptr(unsafe.Pointer(&b[0]))
	})
	setVar(t, &gFree, func(p uintptr) {})
	if !gtkInit() || gtkNewWindow() != 11 {
		t.Fatal("gtk4 wrappers returned unexpected values")
	}
	registerScriptHandler(1, "x")
	if got := jsResultToString(5); got != "val" {
		t.Fatalf("jsResultToString gtk4 = %q", got)
	}
	if platformBackend() != envBackendGTK4 {
		t.Fatalf("platformBackend gtk4 = %q", platformBackend())
	}

	setVar(t, &gtk4, false)
	setVar(t, &gtkInitCheck, func(argc, argv uintptr) bool { return true })
	setVar(t, &gtkWindowNew, func(typ int) uintptr { return 12 })
	setVar(t, &webkitUserContentManagerRegisterHandler, func(manager uintptr, name string) {})
	setVar(t, &webkitJavascriptResultGetJSValue, func(result uintptr) uintptr { return 6 })
	if !gtkInit() || gtkNewWindow() != 12 {
		t.Fatal("gtk3 wrappers returned unexpected values")
	}
	registerScriptHandler(1, "x")
	if got := jsResultToString(5); got != "val" {
		t.Fatalf("jsResultToString gtk3 = %q", got)
	}
	if platformBackend() != envBackendGTK3 {
		t.Fatalf("platformBackend gtk3 = %q", platformBackend())
	}
}

func TestUnixWebviewStubbedOperations(t *testing.T) {
	syncIdleStub(t)
	setVar(t, &haveGdkIcons, false)
	setVar(t, &haveX11Icons, false)
	setVar(t, &appIconList, uintptr(0))
	setVar(t, &appIconARGB, nil)
	setVar(t, &appIconPixbuf, uintptr(0))
	setVar(t, &appIconPix, nil)
	setVar(t, &gtkWindowSetIcon, func(window, icon uintptr) {})
	setVar(t, &gtkWidgetOverrideBackgroundColor, func(widget uintptr, state int32, color *[4]float64) {})
	setVar(t, &gtkWidgetSetVisual, func(widget, visual uintptr) {})
	setVar(t, &webkitWebViewSetBackgroundColor, func(webview uintptr, color *[4]float64) {})
	setVar(t, &gdkScreenGetDefault, func() uintptr { return 0 })
	setVar(t, &gdkScreenGetRGBAVisual, func(screen uintptr) uintptr { return 0 })
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool { return false })

	calls := map[string]int{}
	inc := func(name string) { calls[name]++ }
	setVar(t, &gtkWindowSetResizable, func(window uintptr, resizable bool) { inc("resizable") })
	setVar(t, &gtkWidgetSetSizeRequest, func(widget uintptr, w, h int) { inc("sizeRequest") })
	setVar(t, &gtkWindowSetDefaultSize, func(window uintptr, w, h int) { inc("defaultSize") })
	setVar(t, &gtkWindowResize, func(window uintptr, w, h int) { inc("resize") })
	setVar(t, &gtkWindowSetGeometryHints, func(window, widget uintptr, geom *gdkGeometry, mask int) { inc("hints") })
	setVar(t, &gtkWindowSetChild, func(window, widget uintptr) { inc("setChild") })
	setVar(t, &gtkWidgetSetVisible, func(widget uintptr, visible bool) { inc("visible") })
	setVar(t, &gtkContainerAdd, func(container, widget uintptr) { inc("containerAdd") })
	setVar(t, &gtkWidgetShow, func(widget uintptr) { inc("show") })
	setVar(t, &gtkWidgetHide, func(widget uintptr) { inc("hide") })
	setVar(t, &gtkWidgetGrabFocus, func(widget uintptr) { inc("focus") })
	setVar(t, &gtkWindowPresent, func(window uintptr) { inc("present") })
	setVar(t, &gtkWindowMaximize, func(window uintptr) { inc("maximize") })
	setVar(t, &gtkWindowUnmaximize, func(window uintptr) { inc("unmaximize") })
	setVar(t, &gtkWindowMinimize, func(window uintptr) { inc("minimize") })
	setVar(t, &gtkWindowUnminimize, func(window uintptr) { inc("unminimize") })
	setVar(t, &gtkWindowIconify, func(window uintptr) { inc("iconify") })
	setVar(t, &gtkWindowDeiconify, func(window uintptr) { inc("deiconify") })
	setVar(t, &gtkWindowBeginMoveDrag3, func(window uintptr, button int32, rootX, rootY int32, timestamp uint32) { inc("move3") })
	setVar(t, &gtkWindowBeginResizeDrag3, func(window uintptr, edge int32, button int32, rootX, rootY int32, timestamp uint32) { inc("resize3") })
	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 77 })
	setVar(t, &gdkToplevelBeginMove, func(toplevel, device uintptr, button int32, x, y float64, timestamp uint32) { inc("move4") })
	setVar(t, &gdkToplevelBeginResize, func(toplevel uintptr, edge int32, device uintptr, button int32, x, y float64, timestamp uint32) {
		inc("resize4")
	})
	setVar(t, &gdkToplevelGetState, func(toplevel uintptr) uint32 { return 0 })
	setVar(t, &gtkWidgetGetDisplay, func(widget uintptr) uintptr { return 5 })
	setVar(t, &gdkDisplayGetDefaultSeat, func(display uintptr) uintptr { return 6 })
	setVar(t, &gdkSeatGetPointer, func(seat uintptr) uintptr { return 7 })
	setVar(t, &gtkWidgetGetWindow, func(widget uintptr) uintptr { return 8 })
	setVar(t, &gdkWindowGetState, func(window uintptr) uint32 { return 0 })

	for _, gtk4v := range []bool{false, true} {
		w := &webview{window: 1, webview: 2, ownsWindow: true}
		for _, st := range []State{StateNone, StateMin, StateMax, StateFixed} {
			setVar(t, &gtk4, gtk4v)
			w.applyViewGeometry(&View{Width: 320, Height: 240, State: st})
		}
		setVar(t, &gtk4, gtk4v)
		w.frameless = true
		w.beginWindowMove(dragRequest{Button: 1, ScreenX: 10, ScreenY: 20, ClientX: 3, ClientY: 4, Time: 5})
		w.beginWindowMove(dragRequest{Button: 2})
		w.beginWindowMove(dragRequest{Button: 3})
		w.beginWindowResize(dragRequest{Direction: "se", Button: 1, ClientX: 3, ClientY: 4, ScreenX: 10, ScreenY: 20, Time: 5})
		w.beginWindowResize(dragRequest{Direction: "bad"})
		_ = w.isMaximized()
		_ = w.Maximized()
		w.toggleMaximize()
		_ = w.pointerDevice()
		w.Show()
		w.Hide()
		w.Maximize()
		w.Minimize()
		w.Unminimize()
		w.Unmaximize()
		w.Focus()
		w.Raise()
		w.gtkBackendSwitch(func(p uintptr) { inc("sw4") }, func(p uintptr) { inc("sw3") })
	}
	if calls["resizable"] == 0 || calls["maximize"] == 0 || calls["move3"] == 0 || calls["move4"] == 0 {
		t.Fatalf("expected GTK stubs to be called, got %v", calls)
	}
}

func TestUnixDisplayDetection(t *testing.T) {
	setVar(t, &gdkDisplayGetDefault, func() uintptr { return 1 })
	wl := []byte("wayland-0\x00")
	setVar(t, &gdkDisplayGetName, func(display uintptr) uintptr { return uintptr(unsafe.Pointer(&wl[0])) })
	if !waylandDisplay() || x11Display() {
		t.Fatal("wayland display detection failed")
	}
	runtime.KeepAlive(wl)
	xd := []byte(":0\x00")
	setVar(t, &gdkDisplayGetName, func(display uintptr) uintptr { return uintptr(unsafe.Pointer(&xd[0])) })
	if waylandDisplay() || !x11Display() {
		t.Fatal("x11 display detection failed")
	}
	runtime.KeepAlive(xd)
	setVar(t, &gdkDisplayGetDefault, func() uintptr { return 0 })
	if waylandDisplay() || x11Display() {
		t.Fatal("no display must report neither wayland nor x11")
	}
}

func TestUnixURLNavigationAndEval(t *testing.T) {
	setVar(t, &webkitWebViewLoadURI, func(webview uintptr, uri string) {})
	setVar(t, &webkitWebViewLoadHTML, func(webview uintptr, html string, baseURI uintptr) {})
	setVar(t, &webkitWebViewGetURI, func(webview uintptr) uintptr { return 0 })
	setVar(t, &webkitWebViewEvaluateJavascript, func(webview uintptr, script string, length int, world, source, cancellable, callback, userData uintptr) {
	})
	setVar(t, &webkitWebViewRunJavascript, func(webview uintptr, script string, cancellable, callback, userData uintptr) {})

	w := &webview{webview: 9}
	w.Navigate("app://app/index.html")
	w.Navigate("")
	w.loadHTML("<p>x</p>")
	w.Eval("1+1")
	setVar(t, &haveEvaluateJavascript, true)
	setVar(t, &webkitWebViewGetURI, func(webview uintptr) uintptr { return 1 })
	w.Eval("1+1")
	setVar(t, &haveEvaluateJavascript, false)
	w.Eval("1+1")

	closed := &localServer{closed: true}
	w2 := &webview{contentBase: "http://127.0.0.1:1", transient: closed}
	if got := w2.resolveURL("app://app/x"); got != "app://app/x" {
		t.Fatalf("resolveURL after closing transient = %q", got)
	}
	if w2.contentBase != "" || w2.transient != nil {
		t.Fatal("resolveURL did not clear closed loopback state")
	}
	w3 := &webview{contentBase: "http://127.0.0.1:1"}
	if got := w3.resolveURL("app://app/x?q=1#f"); !strings.HasPrefix(got, "http://127.0.0.1:1/x") {
		t.Fatalf("resolveURL = %q", got)
	}
	if got := (&webview{}).resolveURL("https://example.com"); got != "https://example.com" {
		t.Fatalf("resolveURL passthrough = %q", got)
	}
}

func TestUnixIconAndTransparencyStubs(t *testing.T) {
	setVar(t, &haveGdkIcons, false)
	setVar(t, &haveX11Icons, false)
	setVar(t, &appIconPix, nil)
	setVar(t, &appIconPixbuf, uintptr(0))
	setVar(t, &appIconBytes, uintptr(0))
	setVar(t, &appIconList, uintptr(0))
	setVar(t, &appIconARGB, nil)
	if err := gtk4InstallAppIcon([]byte{1, 2, 3, 4}, 1, 1); err != nil {
		t.Fatalf("gtk4InstallAppIcon with no icon backends: %v", err)
	}

	setVar(t, &gtk4, true)
	setVar(t, &haveX11Icons, true)
	setVar(t, &haveGdkIcons, false)
	if err := gtk4InstallAppIcon([]byte{10, 20, 30, 128}, 1, 1); err != nil {
		t.Fatal(err)
	}
	if len(appIconARGB) != 3 {
		t.Fatalf("appIconARGB len = %d, want 3", len(appIconARGB))
	}
	setVar(t, &haveGdkIcons, true)
	setVar(t, &gBytesNew, func(data unsafe.Pointer, size uintptr) uintptr { return 0 })
	if err := gtk4InstallAppIcon([]byte{1, 2, 3, 255}, 1, 1); err == nil {
		t.Fatal("expected g_bytes_new failure")
	}
	setVar(t, &gBytesNew, func(data unsafe.Pointer, size uintptr) uintptr { return 21 })
	setVar(t, &gdkMemoryTextureNew, func(width, height, format int32, bytes, stride uintptr) uintptr { return 0 })
	if err := gtk4InstallAppIcon([]byte{1, 2, 3, 255}, 1, 1); err == nil {
		t.Fatal("expected gdk_memory_texture_new failure")
	}
	setVar(t, &gdkMemoryTextureNew, func(width, height, format int32, bytes, stride uintptr) uintptr { return 22 })
	setVar(t, &gListAppend, func(list, data uintptr) uintptr { return 23 })
	if err := gtk4InstallAppIcon([]byte{1, 2, 3, 255}, 1, 1); err != nil {
		t.Fatal(err)
	}
	appIconList = 23

	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 77 })
	setVar(t, &gdkToplevelSetIconList, func(toplevel, list uintptr) {})
	setVar(t, &gdkDisplayGetDefault, func() uintptr { return 1 })
	dispName := []byte(":0\x00")
	setVar(t, &gdkDisplayGetName, func(display uintptr) uintptr { return uintptr(unsafe.Pointer(&dispName[0])) })
	setVar(t, &gdkX11SurfaceGetXid, func(surface uintptr) uintptr { return 31 })
	setVar(t, &gdkX11DisplayGetXdisplay, func(display uintptr) uintptr { return 32 })
	setVar(t, &xInternAtom, func(display uintptr, name string, onlyIfExists int32) uintptr { return 33 })
	setVar(t, &xChangeProperty, func(display, window, property, typeAtom uintptr, format int32, mode int32, data uintptr, nelements int32) int32 {
		return 0
	})
	w := &webview{window: 4}
	w.applySurfaceIconList()
	w.applyX11WindowIcon()
	runtime.KeepAlive(dispName)

	// gtk3 icon install paths
	setVar(t, &gtk4, false)
	setVar(t, &gdkPixbufNewFromData, func(data unsafe.Pointer, colorspace, hasAlpha, bitsPerSample, width, height, rowstride int32, destroyNotify, destroyData uintptr) uintptr {
		return 0
	})
	setVar(t, &gtkWindowSetDefaultIcon, func(icon uintptr) {})
	if err := gtk3InstallAppIcon([]byte{1, 2, 3, 4}, 1, 1); err == nil {
		t.Fatal("expected gdk_pixbuf_new_from_data failure")
	}
	setVar(t, &gdkPixbufNewFromData, func(data unsafe.Pointer, colorspace, hasAlpha, bitsPerSample, width, height, rowstride int32, destroyNotify, destroyData uintptr) uintptr {
		return 41
	})
	if err := gtk3InstallAppIcon([]byte{1, 2, 3, 4}, 1, 1); err != nil {
		t.Fatal(err)
	}
	setVar(t, &gtkWindowSetIcon, func(window, icon uintptr) {})
	w.applyGTKWindowIcon()

	// Transparency helpers.
	setVar(t, &webkitWebViewSetBackgroundColor, func(webview uintptr, color *[4]float64) {})
	setVar(t, &gdkScreenGetDefault, func() uintptr { return 1 })
	setVar(t, &gdkScreenGetRGBAVisual, func(screen uintptr) uintptr { return 2 })
	setVar(t, &gtkWidgetSetVisual, func(widget, visual uintptr) {})
	setVar(t, &gtkWidgetOverrideBackgroundColor, func(widget uintptr, state int32, color *[4]float64) {})
	setVar(t, &gtkCssProviderNew, func() uintptr { return 3 })
	setVar(t, &gtkCssProviderLoadFromString, func(provider uintptr, css string, length int) {})
	setVar(t, &gtkWidgetGetStyleContext, func(widget uintptr) uintptr { return 4 })
	setVar(t, &gtkStyleContextAddProvider, func(context, provider uintptr, priority uint32) {})

	wt := &webview{window: 1, webview: 2, ownsWindow: true, frameless: true}
	wt.applyTransparentBackground()
	setVar(t, &gtk4, true)
	wt.applyTransparentBackground()
	makeWindowTransparent(1)
	setVar(t, &gtkCssProviderNew, func() uintptr { return 0 })
	makeWindowTransparent(1)
}

func TestUnixInitWindowAndDestroy(t *testing.T) {
	syncIdleStub(t)
	setVar(t, &gtk4, true)
	setVar(t, &gtkInitCheck0, func() bool { return true })
	setVar(t, &gtkWindowNew0, func() uintptr { return 50 })
	setVar(t, &gtkWindowSetDecorated, func(window uintptr, decorated bool) {})
	setVar(t, &gSignalConnectData, func(instance uintptr, signal string, handler, data, destroy uintptr, flags int) uint64 { return 1 })
	setVar(t, &webkitWebViewNew, func() uintptr { return 60 })
	setVar(t, &gObjectRefSink, func(obj uintptr) uintptr { return obj })
	setVar(t, &webkitWebViewGetUserContentManager, func(webview uintptr) uintptr { return 0 })
	setVar(t, &webkitRegisterHandler3, func(manager uintptr, name string, world uintptr) {})
	setVar(t, &webkitUserScriptNew, func(source string, frames, time int, allow, block uintptr) uintptr { return 70 })
	setVar(t, &webkitUserContentManagerRemoveAllScripts, func(manager uintptr) {})
	setVar(t, &webkitUserContentManagerAddScript, func(manager, script uintptr) {})
	setVar(t, &webkitUserScriptUnref, func(script uintptr) {})

	w := &webview{id: 1, frameless: true, ownsWindow: true}
	if err := w.initWindow(0); err != nil {
		t.Fatal(err)
	}
	if w.window != 50 || w.webview != 60 {
		t.Fatalf("initWindow = window %d webview %d", w.window, w.webview)
	}
	w2 := &webview{id: 2, ownsWindow: true}
	if err := w2.initWindow(0x99); err != nil {
		t.Fatal(err)
	}
	if w2.window != 0x99 || w2.ownsWindow {
		t.Fatal("initWindow external handle was not adopted")
	}
	setVar(t, &gtkInitCheck0, func() bool { return false })
	w3 := &webview{id: 3, ownsWindow: true}
	if err := w3.initWindow(0); err == nil {
		t.Fatal("expected initWindow error when gtk_init_check fails")
	}

	setVar(t, &gSignalHandlersDisconnectMatched, func(instance uintptr, mask int, signalID, detail uint32, closure, fn, data uintptr) uint32 { return 0 })
	setVar(t, &gtkWindowClose, func(window uintptr) {})
	setVar(t, &gObjectUnref, func(obj uintptr) {})
	oldRuntime := activeRuntime.Swap(nil)
	t.Cleanup(func() { activeRuntime.Store(oldRuntime) })
	wd := &webview{window: 1, webview: 2, manager: 3, ownsWindow: true}
	wd.Destroy()
	if wd.window != 0 || wd.webview != 0 || wd.manager != 0 {
		t.Fatal("Destroy did not clear native handles")
	}
	wo := &webview{ownsWindow: true}
	wo.Destroy()

	rr := &webview{}
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool {
		rr.stopRunLoop = true
		return true
	})
	rr.Run()
	rr.Terminate()
	rr.Dispatch(func() {})
	if rr.Window() != nil {
		t.Fatal("Window() on zero webview must be nil")
	}
	rr.onWindowDestroy()
}

func TestUnixBindEvalOnMessageAndScripts(t *testing.T) {
	syncIdleStub(t)
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })

	w := &webview{bindings: map[string]binding{}}
	if err := w.BindBatch([]bindItem{{name: "hello", vals: []any{func() string { return "hi" }}}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Unbind("missing"); err == nil {
		t.Fatal("expected error unbinding a missing name")
	}
	if err := w.Unbind("hello"); err != nil {
		t.Fatal(err)
	}

	// Stubbed script rebuild path.
	setVar(t, &webkitUserContentManagerRemoveAllScripts, func(manager uintptr) {})
	setVar(t, &webkitUserContentManagerAddScript, func(manager, script uintptr) {})
	setVar(t, &webkitUserScriptNew, func(source string, frames, time int, allow, block uintptr) uintptr { return 1 })
	setVar(t, &webkitUserScriptUnref, func(script uintptr) {})
	ws := &webview{manager: 5}
	ws.pushUserScript("console.log(1);")
	if len(ws.userScriptSrcs) != 1 {
		t.Fatal("pushUserScript did not store the script")
	}
	addUserScript(5, "x;")

	// onMessage paths that do not require reply machinery.
	wo := &webview{bindings: map[string]binding{}}
	wo.onMessage("not json")
	wo.onMessage(`{"id":"1","method":"windowMaximize","params":[]}`)
	wo.onMessage(`{"id":"1","method":"windowDrag","params":[]}`)
	wo.onMessage(`{"id":"1","method":"windowResize","params":[]}`)
	wo.onMessage(`{"id":"1","method":"unknown","params":[]}`)
	wo.onMessage(`{"id":"1","method":"bind-error","params":[]}`)
	wo.onMessage(`{"id":"1","method":"hello","params":[]}`)
	wo.evalReplyBatch("void 0;")

	strict := &viewSecurity{strict: true}
	wst := &webview{security: strict, bindings: map[string]binding{}}
	wst.onMessage(`{"id":"1","method":"x","params":[]}`)

	setVar(t, &gtk4, false)
	wt := &webview{bindings: map[string]binding{}, manager: 0}
	if err := wt.BindBatch([]bindItem{{name: "fn", vals: []any{func(x int) int { return x }}}}); err != nil {
		t.Fatal(err)
	}
	if err := wt.Unbind("fn"); err != nil {
		t.Fatal(err)
	}
	wt.onMessage(`{"id":"1","method":"fn","params":[1]}`)
	_ = wt.bindingEntries()
}

func TestUnixMiscStubs(t *testing.T) {
	// applyWebKitMemoryPressureSettings paths.
	setVar(t, &webkitWebsiteDataManagerSetMemoryPressureSettings, func(settings uintptr) {})
	setVar(t, &webkitMemoryPressureSettingsNew, func() uintptr { return 0 })
	setVar(t, &webkitMemoryPressureSettingsFree, func(settings uintptr) {})
	setVar(t, &webkitMemoryPressureSettingsSetMemoryLimit, func(settings uintptr, limit uint32) {})
	setVar(t, &webkitMemoryPressureSettingsSetKillThreshold, func(settings uintptr, value float64) {})
	applyWebKitMemoryPressureSettings()
	setVar(t, &webkitMemoryPressureSettingsNew, func() uintptr { return 1 })
	applyWebKitMemoryPressureSettings()

	// configureWebKitView branches.
	setVar(t, &webkitWebViewGetContext, func(webview uintptr) uintptr { return 1 })
	setVar(t, &webkitWebContextSetCacheModel, func(ctx uintptr, model int32) {})
	configureWebKitView(nil)
	configureWebKitView(&webview{webview: 0})
	configureWebKitView(&webview{webview: 1})
	setVar(t, &webkitWebViewGetContext, func(webview uintptr) uintptr { return 0 })
	configureWebKitView(&webview{webview: 1})

	// markReady and security helpers.
	readyCount := 0
	w := &webview{onReady: func() { readyCount++ }}
	w.markReady()
	w.markReady()
	if readyCount != 1 {
		t.Fatalf("markReady ran %d times", readyCount)
	}
	if !w.bridgeAllowed() || !w.sessionOK("") {
		t.Fatal("permissive view must allow bridge calls")
	}
	if w.authorizeBind("x") != nil {
		t.Fatal("permissive view must authorize bindings")
	}

	// localServer / dropLoopback.
	ws := &webview{}
	ws.dropLoopback()
	ls, base, err := startLocalServer(func(*contentRequest) *contentResponse {
		return &contentResponse{Body: []byte("ok"), MIME: "text/plain"}
	})
	if err != nil {
		t.Fatal(err)
	}
	ws = &webview{contentBase: base, transient: ls, contentOrigin: originOf(base)}
	ws.dropLoopback()
	if ws.transient != nil || ws.contentBase != "" {
		t.Fatal("dropLoopback did not close the loopback server")
	}

	_ = errors.New("")
	_ = json.Marshal
}
