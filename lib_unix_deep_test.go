//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"testing"
	"unsafe"
)

func stubNewViewEngine(t *testing.T) {
	t.Helper()
	setVar(t, &gtk4, true)
	setVar(t, &gtkInitCheck0, func() bool { return true })
	setVar(t, &gtkWindowNew0, func() uintptr { return 100 })
	setVar(t, &gtkWindowSetDecorated, func(window uintptr, decorated bool) {})
	setVar(t, &gSignalConnectData, func(instance uintptr, signal string, handler, data, destroy uintptr, flags int) uint64 { return 1 })
	setVar(t, &gtkWidgetSetVisible, func(widget uintptr, visible bool) {})
	setVar(t, &gtkWindowSetDefaultSize, func(window uintptr, w, h int) {})
	setVar(t, &gtkWindowSetResizable, func(window uintptr, resizable bool) {})
	setVar(t, &gtkWidgetSetSizeRequest, func(widget uintptr, w, h int) {})
	setVar(t, &gtkWidgetGrabFocus, func(widget uintptr) {})
	setVar(t, &gtkWindowPresent, func(window uintptr) {})
	setVar(t, &gtkWindowClose, func(window uintptr) {})
	setVar(t, &gtkWindowSetChild, func(window, widget uintptr) {})
	setVar(t, &gtkContainerAdd, func(container, widget uintptr) {})
	setVar(t, &gtkWidgetShow, func(widget uintptr) {})
	setVar(t, &gtkWindowResize, func(window uintptr, width, height int) {})
	setVar(t, &gtkWindowSetGeometryHints, func(window, widget uintptr, geom *gdkGeometry, mask int) {})
	setVar(t, &gtkWindowSetIcon, func(window, icon uintptr) {})
	setVar(t, &gtkWindowMaximize, func(window uintptr) {})
	setVar(t, &gtkWindowUnmaximize, func(window uintptr) {})
	setVar(t, &gtkWindowMinimize, func(window uintptr) {})
	setVar(t, &gtkWindowUnminimize, func(window uintptr) {})
	setVar(t, &gtkWindowIconify, func(window uintptr) {})
	setVar(t, &gtkWindowDeiconify, func(window uintptr) {})
	setVar(t, &gtkWidgetHide, func(widget uintptr) {})
	setVar(t, &gdkToplevelSetIconList, func(toplevel, list uintptr) {})
	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 0 })
	setVar(t, &gtkCssProviderNew, func() uintptr { return 1 })
	setVar(t, &gtkCssProviderLoadFromString, func(provider uintptr, css string, length int) {})
	setVar(t, &gtkWidgetGetStyleContext, func(widget uintptr) uintptr { return 1 })
	setVar(t, &gtkStyleContextAddProvider, func(context, provider uintptr, priority uint32) {})
	setVar(t, &gtkWidgetGetDisplay, func(widget uintptr) uintptr { return 0 })
	setVar(t, &gtkWidgetGetWindow, func(widget uintptr) uintptr { return 0 })
	setVar(t, &gdkWindowGetState, func(window uintptr) uint32 { return 0 })
	setVar(t, &gdkDisplayGetDefault, func() uintptr { return 0 })
	setVar(t, &webkitWebViewNew, func() uintptr { return 200 })
	setVar(t, &webkitWebViewGetContext, func(webview uintptr) uintptr { return 0 })
	setVar(t, &webkitWebContextSetCacheModel, func(ctx uintptr, model int32) {})
	setVar(t, &gObjectRefSink, func(obj uintptr) uintptr { return obj })
	setVar(t, &gObjectUnref, func(obj uintptr) {})
	setVar(t, &gSignalHandlersDisconnectMatched, func(instance uintptr, mask int, signalID, detail uint32, closure, fn, data uintptr) uint32 { return 0 })
	setVar(t, &webkitWebViewGetUserContentManager, func(webview uintptr) uintptr { return 300 })
	setVar(t, &webkitRegisterHandler3, func(manager uintptr, name string, world uintptr) {})
	setVar(t, &webkitUserScriptNew, func(source string, frames, time int, allow, block uintptr) uintptr { return 400 })
	setVar(t, &webkitUserContentManagerRemoveAllScripts, func(manager uintptr) {})
	setVar(t, &webkitUserContentManagerAddScript, func(manager, script uintptr) {})
	setVar(t, &webkitUserScriptUnref, func(script uintptr) {})
	setVar(t, &webkitWebViewGetSettings, func(webview uintptr) uintptr { return 500 })
	setVar(t, &webkitSettingsSetEnableMediaStream, func(settings uintptr, enabled bool) {})
	setVar(t, &webkitSettingsSetJavascriptCanAccessClipboard, func(settings uintptr, enabled bool) {})
	setVar(t, &webkitSettingsSetEnableWriteConsoleToStdout, func(settings uintptr, enabled bool) {})
	setVar(t, &webkitSettingsSetEnableDeveloperExtras, func(settings uintptr, enabled bool) {})
	setVar(t, &webkitSettingsSetEnableJavascript, func(settings uintptr, enabled bool) {})
	setVar(t, &webkitWebViewSetBackgroundColor, func(webview uintptr, color *[4]float64) {})
	setVar(t, &webkitWebViewLoadURI, func(webview uintptr, uri string) {})
	setVar(t, &webkitWebViewGetURI, func(webview uintptr) uintptr { return 0 })
	setVar(t, &haveGdkIcons, false)
	setVar(t, &haveX11Icons, false)
	setVar(t, &appIconList, uintptr(0))
	setVar(t, &appIconARGB, nil)
	setVar(t, &appIconPixbuf, uintptr(0))
	setVar(t, &appIconPix, nil)
	syncIdleStub(t)
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool { return false })
}

func TestNewViewAndShowInitialViewStubs(t *testing.T) {
	if err := ensureInit(); err != nil {
		t.Skipf("GTK/WebKit stack unavailable: %v", err)
	}
	oldRuntime := activeRuntime.Swap(nil)
	t.Cleanup(func() { activeRuntime.Store(oldRuntime) })
	stubNewViewEngine(t)

	v := &View{Width: 320, Height: 240, State: StateFixed, Debug: true}
	w, err := newView(v, nil)
	if err != nil {
		t.Fatalf("newView: %v", err)
	}
	if w == nil || w.window != 100 || w.webview != 200 {
		t.Fatalf("newView result = %+v", w)
	}
	if w.isWindowShown != true || w.manager != 300 {
		t.Fatalf("newView did not show/initialize: shown=%v manager=%d", w.isWindowShown, w.manager)
	}
	w.Destroy()

	// External window handle path.
	ext := &View{Width: 200, Height: 100}
	//nolint:gosec // test-only opaque handle
	w2, err := newView(ext, nil)
	if err != nil {
		t.Fatalf("newView ext: %v", err)
	}
	w2.Destroy()

	// gtk_init failure path.
	setVar(t, &gtkInitCheck0, func() bool { return false })
	if _, err := newView(&View{}, nil); err == nil {
		t.Fatal("newView should fail when gtk_init_check fails")
	}
	setVar(t, &gtkInitCheck0, func() bool { return true })

	// App.Show success via showInitialView.
	a := &App{Name: "Stub App"}
	view := &View{URL: "app://app/index.html", Width: 320, Height: 240}
	if err := a.Show(view); err != nil {
		t.Fatalf("App.Show: %v", err)
	}
	waitIcons(t, a)
	if view.w == nil {
		t.Fatal("App.Show did not attach a webview")
	}
	if view.w.events == nil {
		t.Fatal("App.Show did not install events bridge")
	}
	view.Close()
	if view.w != nil {
		t.Fatal("View.Close did not clear webview")
	}

	// Show failure after newView: invalid binding name.
	a2 := &App{Name: "Bad Bind"}
	if err := a2.Show(&View{URL: "app://app/index.html", Bind: map[string]any{"bad name": 1}}); err == nil {
		t.Fatal("App.Show with invalid binding name should fail")
	}
	// Events disabled by strict security policy.
	a3 := &App{Name: "Strict", Security: Security{Strict: true, Capabilities: []Capability{{
		Windows: []string{"main"}, Permissions: []PermissionGrant{{Identifier: "x"}},
	}}}}
	v3 := &View{Label: "main", URL: "app://app/index.html"}
	if err := a3.Show(v3); err != nil {
		t.Fatalf("strict App.Show: %v", err)
	}
	waitIcons(t, a3)
	if v3.w.events != nil {
		t.Fatal("strict view without events grant should not install events")
	}
	v3.Close()
}

// waitIcons waits for the asynchronous startup icon install started by
// App.Show, so test cleanup cannot restore stubbed GTK hooks while that
// goroutine still reads them.
func waitIcons(t *testing.T, a *App) {
	t.Helper()
	s, err := a.begin()
	if err != nil || s == nil {
		return
	}
	s.iconsMu.Lock()
	ready := s.iconsReady
	started := s.iconsStarted
	s.iconsMu.Unlock()
	if started && ready != nil {
		<-ready
	}
}

func TestUnixRemainingBranchStubs(t *testing.T) {
	if err := ensureInit(); err != nil {
		t.Skipf("GTK/WebKit stack unavailable: %v", err)
	}
	stubNewViewEngine(t)

	// performOnMain worker path with stubbed dispatch.
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return false })
	ran := false
	performOnMain(func() { ran = true })
	if !ran {
		t.Fatal("performOnMain worker path did not run")
	}

	// Geometry with zero sizes uses defaults and gtk4 path.
	w := &webview{window: 10, webview: 11}
	w.applyViewGeometry(&View{})
	// gtk4 true/false initial sizing.
	setVar(t, &gtk4, true)
	w.applyInitialWindowSize(100, 80)
	setVar(t, &gtk4, false)
	setVar(t, &gtkWindowResize, func(window uintptr, ww, hh int) {})
	w.applyInitialWindowSize(100, 80)

	// toggleMaximize both branches.
	setVar(t, &gtkWindowMaximize, func(window uintptr) {})
	setVar(t, &gtkWindowUnmaximize, func(window uintptr) {})
	setVar(t, &gtk4, false)
	setVar(t, &gtkWidgetGetWindow, func(widget uintptr) uintptr { return 1 })
	setVar(t, &gdkWindowGetState, func(window uintptr) uint32 { return 0 })
	w.toggleMaximize()
	setVar(t, &gdkWindowGetState, func(window uintptr) uint32 { return gdkStateMaximized })
	w.toggleMaximize()
	// isMaximized nil/window-zero and gtk4 paths.
	(&webview{}).toggleMaximize()
	if (&webview{}).isMaximized() {
		t.Fatal("zero webview should not be maximized")
	}
	setVar(t, &gtkWidgetGetWindow, func(widget uintptr) uintptr { return 0 })
	if w.isMaximized() {
		t.Fatal("nil gdk window should not be maximized")
	}
	setVar(t, &gtk4, true)
	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 0 })
	if w.isMaximized() {
		t.Fatal("nil surface should not be maximized")
	}
	// pointerDevice branches.
	setVar(t, &gtkWidgetGetDisplay, func(widget uintptr) uintptr { return 0 })
	if w.pointerDevice() != 0 {
		t.Fatal("pointerDevice with no display should be zero")
	}
	setVar(t, &gtkWidgetGetDisplay, func(widget uintptr) uintptr { return 1 })
	setVar(t, &gdkDisplayGetDefaultSeat, func(display uintptr) uintptr { return 0 })
	if w.pointerDevice() != 0 {
		t.Fatal("pointerDevice with no seat should be zero")
	}
	setVar(t, &gdkDisplayGetDefaultSeat, func(display uintptr) uintptr { return 2 })
	setVar(t, &gdkSeatGetPointer, func(seat uintptr) uintptr { return 3 })
	if w.pointerDevice() != 3 {
		t.Fatal("pointerDevice should return pointer")
	}

	// beginWindowMoveGTK4 surface zero and success paths.
	setVar(t, &gdkToplevelBeginMove, func(toplevel, device uintptr, button int32, x, y float64, timestamp uint32) {})
	w.frameless = true
	w.beginWindowMoveGTK4(1, 2, 3, 4)
	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 7 })
	w.beginWindowMoveGTK4(1, 2, 3, 4)
	// beginWindowResize gtk4 surface zero/success.
	setVar(t, &gdkToplevelBeginResize, func(toplevel uintptr, edge int32, device uintptr, button int32, x, y float64, timestamp uint32) {})
	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 0 })
	w.beginWindowResize(dragRequest{Direction: "se", Button: 1})
	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 7 })
	w.beginWindowResize(dragRequest{Direction: "se", Button: 1})

	// Hide/Maximize/Minimize/Unminimize/Unmaximize gtk4 and gtk3 branches.
	setVar(t, &gtkWindowMaximize, func(window uintptr) {})
	setVar(t, &gtkWindowUnmaximize, func(window uintptr) {})
	setVar(t, &gtkWindowMinimize, func(window uintptr) {})
	setVar(t, &gtkWindowUnminimize, func(window uintptr) {})
	setVar(t, &gtkWindowIconify, func(window uintptr) {})
	setVar(t, &gtkWindowDeiconify, func(window uintptr) {})
	setVar(t, &gtkWidgetShow, func(widget uintptr) {})
	setVar(t, &gtkWidgetHide, func(widget uintptr) {})
	setVar(t, &gtk4, false)
	w.Show()
	w.Hide()
	w.Maximize()
	w.Minimize()
	w.Unminimize()
	w.Unmaximize()
	setVar(t, &gtk4, true)
	w.Show()
	w.Hide()
	w.Maximize()
	w.Minimize()
	w.Unminimize()
	w.Unmaximize()

	// applyX11WindowIcon early-return branches.
	setVar(t, &haveX11Icons, false)
	w.applyX11WindowIcon()
	setVar(t, &haveX11Icons, true)
	setVar(t, &appIconARGB, nil)
	w.applyX11WindowIcon()
	setVar(t, &appIconARGB, []uintptr{1})
	setVar(t, &gdkDisplayGetDefault, func() uintptr { return 0 })
	w.applyX11WindowIcon()
	setVar(t, &gdkDisplayGetDefault, func() uintptr { return 1 })
	setVar(t, &gdkDisplayGetName, func(display uintptr) uintptr { return 0 })
	w.applyX11WindowIcon()
	setVar(t, &gdkDisplayGetName, func(display uintptr) uintptr {
		b := []byte(":0\x00")
		return uintptr(unsafe.Pointer(&b[0]))
	})
	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 0 })
	w.applyX11WindowIcon()
	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 1 })
	setVar(t, &gdkX11SurfaceGetXid, func(surface uintptr) uintptr { return 0 })
	w.applyX11WindowIcon()
	setVar(t, &gdkX11SurfaceGetXid, func(surface uintptr) uintptr { return 2 })
	setVar(t, &gdkX11DisplayGetXdisplay, func(display uintptr) uintptr { return 0 })
	w.applyX11WindowIcon()
	setVar(t, &gdkX11DisplayGetXdisplay, func(display uintptr) uintptr { return 3 })
	setVar(t, &xInternAtom, func(display uintptr, name string, onlyIfExists int32) uintptr { return 0 })
	w.applyX11WindowIcon()
	setVar(t, &xInternAtom, func(display uintptr, name string, onlyIfExists int32) uintptr { return 4 })
	setVar(t, &xChangeProperty, func(display, window, property, typeAtom uintptr, format int32, mode int32, data uintptr, nelements int32) int32 {
		return 0
	})
	w.applyX11WindowIcon()

	// onMessage binding call and scope-deny branches.
	w3 := &webview{bindings: map[string]binding{}, calls: workQueue{}}
	fn, err := wrapBinding(func() string { return "ok" })
	if err != nil {
		t.Fatal(err)
	}
	w3.bindings["hello"] = binding{name: "hello", kind: bindingFunc, fn: fn, gettable: true}
	w3.onMessage(`{"id":"1","method":"hello","params":[]}`)
	w3.stopReplies()
	strict := &viewSecurity{strict: true, session: "tok", grants: map[string][]PermissionGrant{
		"hello": {{Identifier: "hello", Deny: []ScopeGlob{"/denied"}}},
	}}
	// session mismatch returns early.
	w4 := &webview{bindings: map[string]binding{"hello": {name: "hello", kind: bindingFunc, fn: fn}}, security: strict}
	w4.onMessage(`{"id":"1","method":"hello","params":[],"session":"bad"}`)
	// checkScope error path (hello has no path scope args, so register one).
	RegisterScope("hello", []int{0}, nil)
	fn2, _ := wrapBinding(func(s string) string { return s })
	w4.bindings["hello"] = binding{name: "hello", kind: bindingFunc, fn: fn2}
	w4.onMessage(`{"id":"1","method":"hello","params":["/denied"],"session":"tok"}`)
	w4.stopReplies()
}
