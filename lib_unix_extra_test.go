//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/malivvan/appkit/dialog"
)

func TestUnixExtraWrappers(t *testing.T) {
	syncIdleStub(t)
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool { return false })
	setVar(t, &gtkWidgetGrabFocus, func(widget uintptr) {})
	setVar(t, &gtkWindowPresent, func(window uintptr) {})
	setVar(t, &gtkWidgetSetVisible, func(widget uintptr, visible bool) {})
	setVar(t, &gtkWidgetShow, func(widget uintptr) {})
	setVar(t, &gtkWidgetHide, func(widget uintptr) {})
	setVar(t, &gtkWindowMaximize, func(window uintptr) {})
	setVar(t, &gtkWindowUnmaximize, func(window uintptr) {})
	setVar(t, &gtkWindowMinimize, func(window uintptr) {})
	setVar(t, &gtkWindowUnminimize, func(window uintptr) {})
	setVar(t, &gtkWindowIconify, func(window uintptr) {})
	setVar(t, &gtkWindowDeiconify, func(window uintptr) {})
	setVar(t, &gtkWindowClose, func(window uintptr) {})
	setVar(t, &gtkWindowSetIcon, func(window, icon uintptr) {})
	setVar(t, &gtkNativeGetSurface, func(native uintptr) uintptr { return 0 })
	setVar(t, &gtkWidgetGetWindow, func(widget uintptr) uintptr { return 0 })
	setVar(t, &gdkWindowGetState, func(window uintptr) uint32 { return 0 })
	setVar(t, &gSignalHandlersDisconnectMatched, func(instance uintptr, mask int, signalID, detail uint32, closure, fn, data uintptr) uint32 { return 0 })
	setVar(t, &gObjectUnref, func(obj uintptr) {})
	setVar(t, &webkitWebViewLoadURI, func(webview uintptr, uri string) {})
	setVar(t, &webkitWebViewGetURI, func(webview uintptr) uintptr { return 0 })
	setVar(t, &gtk4, false)
	setVar(t, &haveGdkIcons, false)
	setVar(t, &haveX11Icons, false)
	setVar(t, &appIconPixbuf, uintptr(0))
	setVar(t, &appIconPix, nil)
	setVar(t, &appIconList, uintptr(0))
	setVar(t, &appIconARGB, nil)

	w := &webview{id: 1, window: 2, webview: 3, ownsWindow: true, frameless: false, bindings: map[string]binding{}}
	w.Init("console.log(1);")
	w.Eval("1+1")
	_ = w.registerSchemes()
	w.serve = func(*contentRequest) *contentResponse { return nil }
	w.webview = 0
	if err := w.registerSchemes(); err == nil {
		t.Fatal("registerSchemes with a nil webview should fail")
	}
	w.webview = 3

	v := &View{w: w, app: &App{}}
	v.Navigate("about:blank")
	v.Eval("1+1")
	v.Focus(false)
	v.Focus(true)
	v.Show()
	v.Hide()
	v.Maximize()
	v.Minimize()
	v.Unminimize()
	v.Unmaximize()
	_ = v.Maximized()
	if _, err := (&View{}).Dialog(dialog.Options{}); err == nil {
		t.Fatal("Dialog on an unshown view should fail")
	}
	v.Close()
	if v.w != nil || v.app != nil {
		t.Fatal("View.Close did not clear handles")
	}

	pumpUI()
	wakeUI()

	// App icon install short-circuits cleanly without icon backends.
	setVar(t, &gtk4, true)
	if err := setAppIcon(embeddedIcon, "Coverage"); err != nil {
		t.Fatalf("setAppIcon gtk4 without backends: %v", err)
	}
}

func TestUnixAppHelpers(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "data"))
	if got, err := xdgDataDir(); err != nil || got != filepath.Join(tmp, "data") {
		t.Fatalf("xdgDataDir env = %q, %v", got, err)
	}
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", tmp)
	if got, err := xdgDataDir(); err != nil || got != filepath.Join(tmp, ".local", "share") {
		t.Fatalf("xdgDataDir home = %q, %v", got, err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	d := newAutostartDriver(appSetup{})
	if d == nil {
		t.Fatal("newAutostartDriver returned nil")
	}
	if ad, err := (&xdgAutostart{name: "x"}).autostartDir(); err != nil || ad != filepath.Join(tmp, "cfg", "autostart") {
		t.Fatalf("autostartDir env = %q, %v", ad, err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	if ad, err := (&xdgAutostart{name: "x"}).autostartDir(); err != nil || ad != filepath.Join(tmp, ".config", "autostart") {
		t.Fatalf("autostartDir home = %q, %v", ad, err)
	}
	if got := unquoteDesktopToken(`a\bc\\d`); got != `abc\d` {
		t.Fatalf("unquoteDesktopToken = %q", got)
	}
	if got := parseDesktopExec("Exec=\"/tmp/My App\" --flag\n"); got != "/tmp/My App" {
		t.Fatalf("parseDesktopExec quoted = %q", got)
	}
	if got := parseDesktopExec("Exec=/usr/bin/app --x\n"); got != "/usr/bin/app" {
		t.Fatalf("parseDesktopExec plain = %q", got)
	}
	if got := parseDesktopExec("Exec=\"unterminated\n"); got != "" {
		t.Fatalf("parseDesktopExec unterminated = %q", got)
	}
	if got := parseDesktopExec("Name=x\n"); got != "" {
		t.Fatalf("parseDesktopExec missing = %q", got)
	}
	// quoteExecToken / flattenDesktopValue edge cases.
	if got := quoteExecToken(`a b"c$d` + "`" + `\e`); got == "" {
		t.Fatal("quoteExecToken returned empty")
	}
	if got := flattenDesktopValue(" a\nb\r c "); got != "a b  c" {
		t.Fatalf("flattenDesktopValue = %q", got)
	}
	// icon helpers.
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.SetNRGBA(1, 1, color.NRGBA{R: 255, A: 255})
	if data := encodePNGImage(img); len(data) == 0 {
		t.Fatal("encodePNGImage returned empty")
	}
	if ladder := iconSizeLadder(48); len(ladder) == 0 || ladder[0] != 48 {
		t.Fatalf("iconSizeLadder(48) = %v", ladder)
	}
	if iconSizeLadder(0) != nil {
		t.Fatal("iconSizeLadder(0) should be nil")
	}
	path := filepath.Join(tmp, "out", "file.txt")
	if wrote, err := writeFileIfDifferent(path, []byte("x")); err != nil || !wrote {
		t.Fatalf("writeFileIfDifferent new = %v, %v", wrote, err)
	}
	if wrote, err := writeFileIfDifferent(path, []byte("x")); err != nil || wrote {
		t.Fatalf("writeFileIfDifferent same = %v, %v", wrote, err)
	}
	if err := atomicWriteFile(filepath.Join(tmp, "atomic.txt"), []byte("data"), 0o644); err != nil {
		t.Fatalf("atomicWriteFile: %v", err)
	}
	if err := atomicWriteFile(filepath.Join(tmp, "missing-dir", "atomic.txt"), []byte("data"), 0o644); err == nil {
		t.Fatal("atomicWriteFile into missing dir should fail")
	}
	_ = os.Getenv("HOME")
}
