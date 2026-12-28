//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"github.com/malivvan/purego"
)

func cbOne(t *testing.T, fn uintptr, a uintptr) uintptr {
	t.Helper()
	var cb func(uintptr) uintptr
	purego.RegisterFunc(&cb, fn)
	return cb(a)
}

func cbTwo(t *testing.T, fn uintptr, a, b uintptr) uintptr {
	t.Helper()
	var cb func(uintptr, uintptr) uintptr
	purego.RegisterFunc(&cb, fn)
	return cb(a, b)
}

func cbThree(t *testing.T, fn uintptr, a, b, c uintptr) uintptr {
	t.Helper()
	var cb func(uintptr, uintptr, uintptr) uintptr
	purego.RegisterFunc(&cb, fn)
	return cb(a, b, c)
}

func TestUnixEnsureInitCallbacks(t *testing.T) {
	if err := ensureInit(); err != nil {
		t.Skipf("engine init unavailable: %v", err)
	}
	if dispatchSourceFn == 0 || messageHandlerFn == 0 || windowDestroyFn == 0 || loadChangedFn == 0 || decidePolicyFn == 0 || freePinnedFn == 0 {
		t.Skip("C callbacks not registered in this build/stack")
	}
	syncIdleStub(t)
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool { return false })

	// freePinnedFn releases a pinned response.
	buf := []byte("pinned-body")
	ptr := pinResponse(buf)
	if ptr == nil {
		t.Fatal("pinResponse returned nil")
	}
	key := uintptr(ptr)
	pinnedMu.Lock()
	_, ok := pinnedResp[key]
	pinnedMu.Unlock()
	if !ok {
		t.Fatal("pinResponse did not register the buffer")
	}
	if got := cbOne(t, freePinnedFn, key); got != 0 {
		t.Fatalf("freePinnedFn return = %d", got)
	}
	pinnedMu.Lock()
	_, ok = pinnedResp[key]
	pinnedMu.Unlock()
	if ok {
		t.Fatal("freePinnedFn did not release the pinned buffer")
	}
	// Unknown key is a no-op.
	if got := cbOne(t, freePinnedFn, 0xdead); got != 0 {
		t.Fatalf("freePinnedFn unknown return = %d", got)
	}

	// dispatchSourceFn runs and removes a queued dispatch.
	ran := false
	dispatchMu.Lock()
	dispatchMap[8123] = func() { ran = true }
	dispatchMu.Unlock()
	if got := cbOne(t, dispatchSourceFn, 8123); got != 0 {
		t.Fatalf("dispatchSourceFn return = %d", got)
	}
	if !ran {
		t.Fatal("dispatchSourceFn did not run the queued func")
	}
	if got := cbOne(t, dispatchSourceFn, 8124); got != 0 {
		t.Fatalf("dispatchSourceFn missing return = %d", got)
	}

	// messageHandlerFn routes to the engine by id.
	msg := []byte(`{"id":"1","method":"absent","params":[]}` + "\x00")
	setVar(t, &jscValueToString, func(value uintptr) uintptr { return uintptr(unsafe.Pointer(&msg[0])) })
	setVar(t, &gFree, func(p uintptr) {})
	w := &webview{bindings: map[string]binding{}}
	id := registerEngine(w)
	if got := cbThree(t, messageHandlerFn, 0, 0, id); got != 0 {
		t.Fatalf("messageHandlerFn return = %d", got)
	}
	if got := cbThree(t, messageHandlerFn, 0, 0, 999999); got != 0 {
		t.Fatalf("messageHandlerFn unknown return = %d", got)
	}

	// loadChangedFn fires markReady only for load event 3.
	ready := false
	w.onReady = func() { ready = true }
	if got := cbThree(t, loadChangedFn, 0, 3, id); got != 0 {
		t.Fatalf("loadChangedFn return = %d", got)
	}
	if !ready {
		t.Fatal("loadChangedFn did not mark the view ready")
	}
	w2 := &webview{bindings: map[string]binding{}}
	id2 := registerEngine(w2)
	if got := cbThree(t, loadChangedFn, 0, 1, id2); got != 0 {
		t.Fatalf("loadChangedFn non-finished return = %d", got)
	}
	if w2.onReadyFired {
		t.Fatal("loadChangedFn marked ready on non-finished event")
	}

	// decidePolicyFn allows mapped URLs and denies others.
	uses, ignores := 0, 0
	setVar(t, &webkitPolicyDecisionUse, func(decision uintptr) { uses++ })
	setVar(t, &webkitPolicyDecisionIgnore, func(decision uintptr) { ignores++ })
	action := uintptr(0)
	setVar(t, &webkitNavigationPolicyDecisionGetNavigationAction, func(decision uintptr) uintptr { return action })
	req := uintptr(0)
	setVar(t, &webkitNavigationActionGetRequest, func(a uintptr) uintptr { return req })
	uriBuf := []byte("https://blocked.example/path\x00")
	setVar(t, &webkitURIRequestGetURI, func(r uintptr) uintptr { return uintptr(unsafe.Pointer(&uriBuf[0])) })

	if got := cbThree(t, decidePolicyFn, 0, 0, id); got != 1 {
		t.Fatalf("decidePolicyFn nil-action return = %d", got)
	}
	if uses != 1 {
		t.Fatalf("uses = %d, want 1", uses)
	}
	// action present, request missing.
	action = 1
	req = 0
	if got := cbThree(t, decidePolicyFn, 0, 0, id); got != 1 {
		t.Fatalf("decidePolicyFn no-request return = %d", got)
	}
	// request present -> URI read; security nil still allows.
	req = 2
	if got := cbThree(t, decidePolicyFn, 0, 0, id); got != 1 {
		t.Fatalf("decidePolicyFn uri return = %d", got)
	}
	// Strict view blocks an unlisted origin.
	w2.security = &viewSecurity{strict: true, session: "tok", grants: map[string][]PermissionGrant{}}
	if got := cbThree(t, decidePolicyFn, 0, 0, id2); got != 1 {
		t.Fatalf("decidePolicyFn strict return = %d", got)
	}
	if ignores != 1 {
		t.Fatalf("ignores = %d, want 1", ignores)
	}
	if got := cbThree(t, decidePolicyFn, 0, 0, 999999); got != 0 {
		t.Fatalf("decidePolicyFn unknown return = %d", got)
	}
	unregisterEngine(id2)

	// windowDestroyFn tears down and unregisters.
	w3 := &webview{bindings: map[string]binding{}}
	id3 := registerEngine(w3)
	w3.id = id3
	if got := cbTwo(t, windowDestroyFn, 0, id3); got != 0 {
		t.Fatalf("windowDestroyFn return = %d", got)
	}
	if lookupEngine(id3) != nil {
		t.Fatal("windowDestroyFn did not unregister the engine")
	}
	if got := cbTwo(t, windowDestroyFn, 0, 999999); got != 0 {
		t.Fatalf("windowDestroyFn unknown return = %d", got)
	}
	unregisterEngine(id)
}

func TestUnixOnMessageWindowAndQueueBranches(t *testing.T) {
	syncIdleStub(t)
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool { return false })
	setVar(t, &gtk4, false)
	setVar(t, &gtkWindowBeginMoveDrag3, func(window uintptr, button int32, rootX, rootY int32, timestamp uint32) {})
	setVar(t, &gtkWindowBeginResizeDrag3, func(window uintptr, edge int32, button int32, rootX, rootY int32, timestamp uint32) {})
	setVar(t, &gtkWindowMaximize, func(window uintptr) {})
	setVar(t, &gtkWindowUnmaximize, func(window uintptr) {})
	setVar(t, &gtkWidgetGetWindow, func(widget uintptr) uintptr { return 0 })
	setVar(t, &gdkWindowGetState, func(window uintptr) uint32 { return 0 })

	w := &webview{bindings: map[string]binding{}, frameless: true, window: 1}
	w.onMessage(`{"method":"` + methodWindowDrag + `","params":[{"button":1,"direction":"n","screenX":1,"screenY":2,"clientX":3,"clientY":4,"time":5}]}`)
	w.onMessage(`{"method":"` + methodWindowResize + `","params":[{"button":1,"direction":"se","screenX":1,"screenY":2,"clientX":3,"clientY":4,"time":5}]}`)
	w.onMessage(`{"method":"` + methodWindowMaximize + `","params":[]}`)
	w.onMessage(`{"method":"` + methodBindError + `","params":[{"name":"x","error":"boom"}]}`)

	// Strict session/scope/queue error paths.
	strict := &viewSecurity{strict: true, session: "tok", grants: map[string][]PermissionGrant{}}
	ws := &webview{bindings: map[string]binding{}, security: strict}
	ws.security.bridgeOn.Store(true)
	fn, err := wrapBinding(func() string { return "ok" })
	if err != nil {
		t.Fatal(err)
	}
	ws.bindings["hello"] = binding{name: "hello", kind: bindingFunc, fn: fn}
	ws.onMessage(`{"id":"1","method":"hello","params":[],"session":"bad"}`)
	// Matching session but scope check fails (no grant registered).
	RegisterScope("hello", []int{0}, nil)
	t.Cleanup(func() {
		scopeMu.Lock()
		delete(scopeRegistry, "hello")
		scopeMu.Unlock()
	})
	ws.onMessage(`{"id":"2","method":"hello","params":["/tmp/x"],"session":"tok"}`)
	// Queue full path.
	ws.security.bridgeOn.Store(true)
	ws.security.session = ""
	RegisterScope("hello", nil, nil)
	ws.calls.tasks = make([]func(), maxQueuedCalls)
	ws.onMessage(`{"id":"3","method":"hello","params":[],"session":""}`)
	t.Cleanup(ws.stopReplies)
}

func TestUnixAnnounceFramelessCSD(t *testing.T) {
	setVar(t, &gtk4, false)
	// Ensure the cached lib handle has no gdk_wayland_window_announce_csd symbol.
	glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skipf("glib unavailable: %v", err)
	}
	setVar(t, &gtkLib, glib)
	called := 0
	setVar(t, &announceCSD, func(window uintptr) { called++ })
	setVar(t, &announceCSDOnce, sync.Once{})

	w := &webview{frameless: true, ownsWindow: true, window: 11}
	// Non-wayland display returns before calling announceCSD.
	wl := []byte("x11-display\x00")
	setVar(t, &gdkDisplayGetDefault, func() uintptr { return 1 })
	setVar(t, &gdkDisplayGetName, func(display uintptr) uintptr { return uintptr(unsafe.Pointer(&wl[0])) })
	w.announceFramelessCSD()
	if called != 0 {
		t.Fatalf("announceCSD called %d times on non-wayland display", called)
	}
	// Wayland with no window handle returns.
	way := []byte("wayland-0\x00")
	setVar(t, &gdkDisplayGetName, func(display uintptr) uintptr { return uintptr(unsafe.Pointer(&way[0])) })
	setVar(t, &gtkWidgetGetWindow, func(widget uintptr) uintptr { return 0 })
	w.announceFramelessCSD()
	if called != 0 {
		t.Fatalf("announceCSD called %d times without a window", called)
	}
	// Wayland with a window calls the resolved function.
	setVar(t, &gtkWidgetGetWindow, func(widget uintptr) uintptr { return 7 })
	w.announceFramelessCSD()
	if called != 1 {
		t.Fatalf("announceCSD called %d times, want 1", called)
	}
}

func TestUnixMiscEarlyReturnAndErrorBranches(t *testing.T) {
	syncIdleStub(t)
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool { return false })
	setVar(t, &gtk4, false)
	setVar(t, &gtkCssProviderNew, func() uintptr { return 0 })
	setVar(t, &gtkCssProviderLoadFromString, func(provider uintptr, css string, length int) {})
	setVar(t, &gtkWidgetGetStyleContext, func(widget uintptr) uintptr { return 1 })
	setVar(t, &gtkStyleContextAddProvider, func(context, provider uintptr, priority uint32) {})
	setVar(t, &webkitWebViewSetBackgroundColor, func(webview uintptr, color *[4]float64) {})
	setVar(t, &gdkScreenGetDefault, func() uintptr { return 0 })
	setVar(t, &gdkScreenGetRGBAVisual, func(screen uintptr) uintptr { return 0 })
	setVar(t, &gtkWidgetSetVisual, func(widget, visual uintptr) {})
	setVar(t, &gtkWidgetOverrideBackgroundColor, func(widget uintptr, state int32, color *[4]float64) {})
	setVar(t, &haveGdkIcons, true)
	setVar(t, &haveX11Icons, false)
	setVar(t, &gBytesNew, func(data unsafe.Pointer, size uintptr) uintptr { return 1 })
	setVar(t, &gdkMemoryTextureNew, func(width, height, format int32, bytes, stride uintptr) uintptr { return 2 })
	setVar(t, &gListAppend, func(list, data uintptr) uintptr { return 3 })
	setVar(t, &appIconList, uintptr(0))
	setVar(t, &appIconBytes, uintptr(0))
	setVar(t, &appIconARGB, nil)

	// Opaque and translucent premultiply paths.
	pix := []byte{10, 20, 30, 255, 10, 20, 30, 128}
	if err := gtk4InstallAppIcon(pix, 2, 1); err != nil {
		t.Fatalf("gtk4InstallAppIcon: %v", err)
	}
	if len(appIconARGB) != 0 {
		t.Fatal("X11 icon data should not be set when haveX11Icons is false")
	}

	// applyTransparentBackground: non-frameless early return, then gtk3 without owner.
	(&webview{}).applyTransparentBackground()
	(&webview{frameless: true, webview: 1, ownsWindow: false}).applyTransparentBackground()
	(&webview{frameless: true, webview: 1, ownsWindow: true}).applyTransparentBackground()

	// makeWindowTransparent: nil provider path and zero provider path.
	setVar(t, &gtkCssProviderNew, nil)
	makeWindowTransparent(1)
	setVar(t, &gtkCssProviderNew, func() uintptr { return 0 })
	makeWindowTransparent(1)
	setVar(t, &gtkCssProviderNew, func() uintptr { return 5 })
	makeWindowTransparent(1)

	// Webview methods on an unshown/hidden handle early-return.
	empty := &webview{}
	empty.Hide()
	empty.Maximize()
	empty.Minimize()
	empty.Unminimize()
	empty.Unmaximize()

	// BindBatch authorization and staging errors.
	strict := &webview{security: &viewSecurity{strict: true, grants: map[string][]PermissionGrant{}}, bindings: map[string]binding{}}
	if err := strict.BindBatch([]bindItem{{name: "denied", vals: []any{1}}}); err == nil {
		t.Fatal("BindBatch should reject unauthorized binding")
	}
	if err := (&webview{bindings: map[string]binding{}}).BindBatch([]bindItem{{name: "bad", vals: []any{func() (int, int, int) { return 0, 0, 0 }}}}); err == nil {
		t.Fatal("BindBatch should reject invalid binding value")
	}

	// applyWebKitMemoryPressureSettings: nil funcs path and settings==0 path.
	setVar(t, &webkitWebsiteDataManagerSetMemoryPressureSettings, nil)
	applyWebKitMemoryPressureSettings()
	setVar(t, &webkitWebsiteDataManagerSetMemoryPressureSettings, func(settings uintptr) {})
	setVar(t, &webkitMemoryPressureSettingsNew, func() uintptr { return 0 })
	setVar(t, &webkitMemoryPressureSettingsFree, func(settings uintptr) {})
	setVar(t, &webkitMemoryPressureSettingsSetMemoryLimit, func(settings uintptr, limit uint32) {})
	setVar(t, &webkitMemoryPressureSettingsSetKillThreshold, func(settings uintptr, value float64) {})
	applyWebKitMemoryPressureSettings()

	// Destroy loop iterating g_main_context_iteration while dispatch is pending.
	pending := uintptr(0)
	setVar(t, &gIdleAddFull, func(priority int, function, data, notify uintptr) uint32 {
		pending = data
		return 0
	})
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool {
		if pending != 0 {
			dispatchMu.Lock()
			f := dispatchMap[pending]
			delete(dispatchMap, pending)
			dispatchMu.Unlock()
			pending = 0
			if f != nil {
				f()
			}
		}
		return false
	})
	setVar(t, &gSignalHandlersDisconnectMatched, func(instance uintptr, mask int, signalID, detail uint32, closure, fn, data uintptr) uint32 { return 0 })
	setVar(t, &gtkWindowClose, func(window uintptr) {})
	setVar(t, &gObjectUnref, func(obj uintptr) {})
	(&webview{id: registerEngineOrZero(), ownsWindow: true, webview: 1}).Destroy()
}

func registerEngineOrZero() uintptr {
	w := &webview{bindings: map[string]binding{}}
	return registerEngine(w)
}

func TestUnixInitErrorAndStacks(t *testing.T) {
	if err := ensureInit(); err != nil {
		t.Skipf("engine init unavailable: %v", err)
	}
	// loadGTK3Stack / loadGTK4Stack: exercise success path when libs exist and
	// verify error wrapping shape.
	gtk, webkit, jsc, err := loadGTK3Stack()
	if err != nil {
		if !strings.Contains(err.Error(), "none of") {
			t.Fatalf("unexpected loadGTK3Stack error: %v", err)
		}
	} else if gtk == 0 || webkit == 0 || jsc == 0 {
		t.Fatal("loadGTK3Stack returned zero handles")
	}
	// dlopenFirst with a nonexistent library covers the error branch.
	if _, err := dlopenFirst("libappkit-definitely-missing.so.0"); err == nil {
		t.Fatal("dlopenFirst should fail for a missing library")
	}
	// linuxBackendOverride unknown value warning.
	t.Setenv("APPKIT_BACKEND", "nonsense")
	if got := linuxBackendOverride(); got != backendAuto {
		t.Fatalf("linuxBackendOverride unknown = %d", got)
	}
	t.Setenv("APPKIT_BACKEND", envBackendGTK3)
	if got := linuxBackendOverride(); got != backendGTK3 {
		t.Fatalf("linuxBackendOverride gtk3 = %d", got)
	}
	t.Setenv("APPKIT_BACKEND", envBackendGTK4)
	if got := linuxBackendOverride(); got != backendGTK4 {
		t.Fatalf("linuxBackendOverride gtk4 = %d", got)
	}
}

var _ = errors.New
