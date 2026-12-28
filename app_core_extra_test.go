package appkit

import (
	"testing"
	"time"

	"github.com/malivvan/appkit/systray"
)

func TestAppCoreCoverageHelpers(t *testing.T) {
	var nilApp *App
	if err := nilApp.Notify("t", "m"); err == nil {
		t.Fatal("nil App.Notify should fail")
	}
	if err := nilApp.Copy([]byte("x")); err == nil {
		t.Fatal("nil App.Copy should fail")
	}
	if _, err := nilApp.Paste(); err == nil {
		t.Fatal("nil App.Paste should fail")
	}
	if got := nilApp.Backend(); got != "" {
		t.Fatalf("nil App.Backend = %q", got)
	}

	a := &App{Name: "Coverage"}
	_ = a.Notify("title", "body")
	_ = a.Copy([]byte("clip"))
	_, _ = a.Paste()
	_ = a.Backend()
	a.Quit()
	_ = a.Wait()

	// startIcons with a tray config scales the tray icon and closes ready.
	s := &appRuntime{cfg: appSetup{
		Name:    "Coverage",
		Systray: &systray.Config{},
		Icon:    embeddedIcon,
	}}
	s.startIcons(nil)
	if icon := s.trayIconForWait(); len(icon) == 0 {
		t.Fatal("trayIconForWait returned no tray icon")
	}
	s.startIcons(nil) // idempotent

	// Wait-without-Show path scales synchronously.
	s2 := &appRuntime{cfg: appSetup{Icon: embeddedIcon}}
	if icon := s2.trayIconForWait(); len(icon) == 0 {
		t.Fatal("synchronous trayIconForWait returned empty")
	}

	v := &View{}
	a.addView(v)
	a.removeView(v)
	a.addView(nil)
	a.removeView(nil)

	s.handleWindowClosed()
	done := make(chan struct{})
	go func() {
		s.signalExit()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("signalExit blocked")
	}
}
