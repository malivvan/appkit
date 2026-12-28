package appkit

import (
	"bytes"
	"image/png"
	"sync/atomic"
	"testing"
)

func TestAddRemoveView(t *testing.T) {
	s := &appRuntime{}
	a := &App{scope: s}
	v := &View{}

	a.addView(v)
	if !s.views[v] {
		t.Fatal("addView did not register the view")
	}
	a.addView(v) // idempotent
	if len(s.views) != 1 {
		t.Fatalf("views = %d, want 1 after duplicate add", len(s.views))
	}
	a.removeView(v)
	if s.views[v] {
		t.Fatal("removeView did not remove the view")
	}

	// nil safety
	var nilApp *App
	nilApp.addView(v)
	nilApp.removeView(v)
	a.addView(nil)
	a.removeView(nil)

	// An App whose runtime scope is not initialised is a no-op.
	unstarted := &App{}
	unstarted.addView(v)
	unstarted.removeView(v)
}

func TestMarkReadyOnce(t *testing.T) {
	calls := 0
	w := &webview{onReady: func() { calls++ }}
	w.markReady()
	w.markReady()
	if calls != 1 {
		t.Fatalf("onReady calls = %d, want 1", calls)
	}
}

func TestDropLoopback(t *testing.T) {
	srv, _, err := startLocalServer(func(*contentRequest) *contentResponse {
		return &contentResponse{Body: []byte("ok"), MIME: "text/plain"}
	})
	if err != nil {
		t.Fatalf("startLocalServer: %v", err)
	}
	w := &webview{transient: srv, contentBase: "http://localhost:1"}
	w.dropLoopback()
	if w.transient != nil || w.contentBase != "" {
		t.Fatalf("dropLoopback left transient=%v base=%q", w.transient, w.contentBase)
	}
	if !srv.isClosed() {
		t.Fatal("dropLoopback did not close the loopback server")
	}
	w.dropLoopback() // idempotent
}

func TestWebviewBindingHelpers(t *testing.T) {
	w := &webview{bindings: map[string]binding{
		"a":          {name: "a", kind: bindingFunc},
		"acc":        {name: "acc", kind: bindingAccessor},
		"acc\x00get": {name: "acc\x00get", kind: bindingFunc},
		"acc\x00set": {name: "acc\x00set", kind: bindingFunc},
	}}
	entries := w.bindingEntries()
	if len(entries) != 2 {
		t.Fatalf("bindingEntries = %d, want 2 (accessor slots skipped)", len(entries))
	}
	for _, e := range entries {
		if isAccessorSlot(e.name) {
			t.Errorf("bindingEntries leaked accessor slot %q", e.name)
		}
	}
	if got := (&webview{eventsGlobal: "bus"}).eventsGlobalName(); got != "bus" {
		t.Fatalf("eventsGlobalName = %q, want bus", got)
	}
}

func TestHandleWindowClosedSignalExit(t *testing.T) {
	s := &appRuntime{cfg: appSetup{Exit: true}, windows: 2}
	s.handleWindowClosed()
	if atomic.LoadInt32(&s.exitFlag) != 0 {
		t.Fatal("exit flagged while a window is still open")
	}
	s.handleWindowClosed()
	if atomic.LoadInt32(&s.exitFlag) != 1 {
		t.Fatal("exit not flagged when the last window closes with Exit set")
	}

	noExit := &appRuntime{cfg: appSetup{Exit: false}, windows: 1}
	noExit.handleWindowClosed()
	if atomic.LoadInt32(&noExit.exitFlag) != 0 {
		t.Fatal("Exit=false must not signal exit")
	}
}

func TestSignalExitIdempotent(t *testing.T) {
	s := &appRuntime{}
	s.signalExit()
	s.signalExit()
	if atomic.LoadInt32(&s.exitFlag) != 1 {
		t.Fatal("exitFlag not set")
	}
}

func TestOnAppWindowClosedUsesActiveRuntime(t *testing.T) {
	prev := activeRuntime.Load()
	defer activeRuntime.Store(prev)

	s := &appRuntime{cfg: appSetup{Exit: true}, windows: 1}
	activeRuntime.Store(s)
	onAppWindowClosed()
	if atomic.LoadInt32(&s.exitFlag) != 1 {
		t.Fatal("onAppWindowClosed did not signal exit on the active runtime")
	}
}

func TestSystrayIconForWaitFallback(t *testing.T) {
	s := &appRuntime{}
	icon := s.trayIconForWait()
	if len(icon) == 0 {
		t.Fatal("trayIconForWait returned an empty icon")
	}
	img, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		t.Fatalf("tray icon is not valid PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != trayIconSize || b.Dy() != trayIconSize {
		t.Fatalf("tray icon bounds = %v, want %dx%d", b, trayIconSize, trayIconSize)
	}

	// A prepared tray icon (iconsStarted path) is returned as-is.
	ready := make(chan struct{})
	close(ready)
	s2 := &appRuntime{iconsStarted: true, iconsReady: ready, trayIcon: []byte{1, 2, 3}}
	if got := s2.trayIconForWait(); len(got) != 3 {
		t.Fatalf("prepared tray icon = %v, want 3 bytes", got)
	}
}

func TestQuitSignalsAndNilSafety(t *testing.T) {
	prev := activeRuntime.Load()
	defer activeRuntime.Store(prev)

	a := &App{}
	a.Quit()
	if a.scope == nil {
		t.Fatal("Quit did not initialize the runtime scope")
	}
	if atomic.LoadInt32(&a.scope.exitFlag) != 1 {
		t.Fatal("Quit did not set exitFlag")
	}

	var nilApp *App
	nilApp.Quit() // must not panic
}
