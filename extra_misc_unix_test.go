//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"encoding/json"
	"errors"
	"image"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/malivvan/appkit/dialog"
	"github.com/malivvan/appkit/systray"
)

type sinkBindErr struct{ err error }

func (s sinkBindErr) Bind(string, ...any) error { return s.err }

type sinkBatchErr struct{ err error }

func (s sinkBatchErr) Bind(string, ...any) error  { return nil }
func (s sinkBatchErr) BindBatch([]bindItem) error { return s.err }

type sinkBatchNoUnbind struct{ bound int }

func (s *sinkBatchNoUnbind) Bind(string, ...any) error { return nil }
func (s *sinkBatchNoUnbind) BindBatch(batch []bindItem) error {
	s.bound += len(batch)
	return nil
}

type sinkUnbindErr struct{}

func (sinkUnbindErr) Bind(string, ...any) error { return nil }
func (sinkUnbindErr) Unbind(string) error       { return errors.New("unbind nope") }

type sinkEventsGlobal struct{}

func (sinkEventsGlobal) Bind(string, ...any) error  { return nil }
func (s sinkEventsGlobal) eventsGlobalName() string { return "custom" }

type sinkStrict struct {
	sinkBatchNoUnbind
	sec *viewSecurity
}

func (s *sinkStrict) securityPolicy() *viewSecurity { return s.sec }

type runEventsEngine struct {
	evals []string
	init  string
	bound map[string]any
}

func (r *runEventsEngine) Init(js string) { r.init = js }
func (r *runEventsEngine) Bind(name string, vals ...any) error {
	if r.bound == nil {
		r.bound = map[string]any{}
	}
	r.bound[name] = vals
	return nil
}
func (r *runEventsEngine) Dispatch(f func()) { f() }
func (r *runEventsEngine) Eval(js string)    { r.evals = append(r.evals, js) }

func TestBindCoreApplyAndScopeBranches(t *testing.T) {
	if err := applyBindings(sinkBindErr{err: errors.New("bind boom")}, map[string]any{"a": 1}, nil); err == nil {
		t.Fatal("applyBindings should surface bindSingle errors")
	}
	if err := applyBindings(sinkBatchErr{err: errors.New("batch boom")}, map[string]any{"a": 1}, nil); err == nil {
		t.Fatal("applyBindings should surface BindBatch errors")
	}
	if err := applyBindings(&sinkBatchNoUnbind{}, map[string]any{"a": 1}, map[string]any{"a": nil}); err == nil {
		t.Fatal("applyBindings should reject engines without Unbind")
	}
	if err := applyBindings(sinkUnbindErr{}, map[string]any{"a": 1}, map[string]any{"a": nil}); err == nil {
		t.Fatal("applyBindings should surface Unbind errors")
	}
	if err := applyBindings(&sinkBatchNoUnbind{}, map[string]any{"bad..name": 1}, nil); err == nil {
		t.Fatal("applyBindings should reject invalid names")
	}
	strict := &sinkStrict{sec: &viewSecurity{strict: true, grants: map[string][]PermissionGrant{"a": {{}}}}}
	if err := applyBindings(strict, map[string]any{"a": 1, "b": 2}, map[string]any{"c": nil}); err != nil {
		t.Fatal(err)
	}
	if strict.bound != 1 {
		t.Fatalf("strict filtered binds = %d, want 1", strict.bound)
	}
	if got := eventsGlobalNameFor(sinkEventsGlobal{}); got != "custom" {
		t.Fatalf("eventsGlobalNameFor custom = %q", got)
	}
	if got := eventsGlobalNameFor(sinkBindErr{}); got != "events" {
		t.Fatalf("eventsGlobalNameFor default = %q", got)
	}
	if cloneBinds(nil) != nil || len(cloneBinds(map[string]any{"x": 1})) != 1 {
		t.Fatal("cloneBinds mismatch")
	}
	if vars := scopeVars("Demo App"); vars["HOME"] == "" || vars["APPCONFIG"] == "" {
		t.Fatalf("scopeVars = %v", vars)
	}
	if got, ok := expandScopeVars("$HOME/a", map[string]string{"HOME": "/h"}); !ok || got != "/h/a" {
		t.Fatalf("expandScopeVars = %q, %v", got, ok)
	}
	if got, ok := expandScopeVars("$", nil); !ok || got != "$" {
		t.Fatalf("expandScopeVars bare $ = %q, %v", got, ok)
	}
	if _, ok := expandScopeVars("$MISSING", map[string]string{"HOME": "/h"}); ok {
		t.Fatal("expandScopeVars unknown var should fail")
	}
	dir := t.TempDir()
	if got, err := resolveScopePath(filepath.Join(dir, "missing", "file.txt")); err != nil || !strings.HasSuffix(got, "file.txt") {
		t.Fatalf("resolveScopePath missing = %q, %v", got, err)
	}
	w := &webview{bindings: map[string]binding{}}
	if err := w.Bind("x", 1); err != nil {
		t.Fatal(err)
	}
}

func TestEventsAndViewHelpers(t *testing.T) {
	eng := &runEventsEngine{}
	ev, err := installEvents(eng, "")
	if err != nil {
		t.Fatal(err)
	}
	got := 0
	cancel := ev.On("ping", func(args ...json.RawMessage) { got++ })
	if err := ev.Emit("ping", 1); err != nil {
		t.Fatal(err)
	}
	if got != 1 || len(eng.evals) == 0 {
		t.Fatalf("events Emit got=%d evals=%d", got, len(eng.evals))
	}
	if err := ev.Emit("ping", make(chan int)); err == nil {
		t.Fatal("Emit of unmarshalable data should fail")
	}
	cancel()
	ev.Off("ping")

	w := &webview{events: ev}
	if cancel := w.On("x", func(...json.RawMessage) {}); cancel == nil {
		t.Fatal("webview.On returned nil cancel")
	}
	w.Off("x")
	if err := w.Emit("x", 1); err != nil {
		t.Fatal(err)
	}
	if err := (&webview{}).Emit("x"); err == nil {
		t.Fatal("Emit without bridge should fail")
	}
	// View-level helpers with a shown webview.
	v := &View{w: w}
	if cancel := v.On("x", func(...json.RawMessage) {}); cancel == nil {
		t.Fatal("View.On returned nil cancel")
	}
	v.Off("x")
	if err := v.Emit("x", 1); err != nil {
		t.Fatal(err)
	}
	syncIdleStub(t)
	setVar(t, &gtkWindowMaximize, func(window uintptr) {})
	setVar(t, &gtkWindowUnmaximize, func(window uintptr) {})
	setVar(t, &gtkWindowMinimize, func(window uintptr) {})
	setVar(t, &gtkWindowUnminimize, func(window uintptr) {})
	setVar(t, &gtkWidgetGrabFocus, func(widget uintptr) {})
	setVar(t, &gtkWindowPresent, func(window uintptr) {})
	setVar(t, &gtkWidgetSetVisible, func(widget uintptr, visible bool) {})
	setVar(t, &gtkWidgetShow, func(widget uintptr) {})
	setVar(t, &gtkWidgetHide, func(widget uintptr) {})
	setVar(t, &gtkWidgetGetWindow, func(widget uintptr) uintptr { return 1 })
	setVar(t, &gdkWindowGetState, func(window uintptr) uint32 { return 0 })
	setVar(t, &gtkWindowClose, func(window uintptr) {})
	setVar(t, &gtk4, false)
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })
	setVar(t, &gSignalHandlersDisconnectMatched, func(instance uintptr, mask int, signalID, detail uint32, closure, fn, data uintptr) uint32 { return 0 })
	setVar(t, &gObjectUnref, func(obj uintptr) {})
	ww := &webview{window: 2, webview: 3, ownsWindow: true}
	v2 := &View{w: ww, app: &App{}}
	v2.Window(func(wnd unsafe.Pointer) {})
	if _, err := v2.Dialog(dialog.Options{Type: "bogus"}); err == nil {
		t.Fatal("Dialog with invalid type should error")
	}
	if _, err := (&webview{window: 2}).Dialog(dialog.Options{Type: "bogus"}); err == nil {
		t.Fatal("webview.Dialog with invalid type should error")
	}
	if v2.Maximized() {
		t.Fatal("stubbed Maximized should be false")
	}
	v2.Close()
	if v2.w != nil {
		t.Fatal("View.Close did not clear w")
	}
	zero := &View{w: &webview{}}
	zero.Close()
	_ = (&View{}).On("x", nil)
	(&View{}).Off("x")
}

func TestLoopbackRawRequests(t *testing.T) {
	srv, base, err := startLocalServerWithCSP(func(req *contentRequest) *contentResponse {
		if strings.HasSuffix(req.URL, "/nil") {
			return nil
		}
		return &contentResponse{Body: []byte("hello"), MIME: "text/plain"}
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()
	addr := strings.TrimPrefix(base, "http://")
	send := func(req string) string {
		conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = io.WriteString(conn, req)
		data, _ := io.ReadAll(conn)
		return string(data)
	}
	if got := send("GET / HTTP/9.9\r\n\r\n"); !strings.Contains(got, "400 Bad Request") {
		t.Fatalf("bad version response = %q", got)
	}
	if got := send("BROKEN\r\n\r\n"); !strings.Contains(got, "400 Bad Request") {
		t.Fatalf("bad request line response = %q", got)
	}
	if got := send("POST / HTTP/1.1\r\nHost: x\r\n\r\n"); !strings.Contains(got, "405 Method Not Allowed") {
		t.Fatalf("POST response = %q", got)
	}
	if got := send("GET /nil HTTP/1.1\r\nHost: x\r\n\r\n"); !strings.Contains(got, "404 Not Found") {
		t.Fatalf("nil resolver response = %q", got)
	}
	if got := send("GET / HTTP/1.1\r\nHost: x\r\n\r\n"); !strings.Contains(got, "hello") || !strings.Contains(got, "200 OK") {
		t.Fatalf("GET response = %q", got)
	}
	head := send("HEAD / HTTP/1.1\r\nHost: x\r\n\r\n")
	if !strings.Contains(head, "200 OK") || strings.Contains(head, "hello") {
		t.Fatalf("HEAD response = %q", head)
	}
	big := "GET / HTTP/1.1\r\nHost: x\r\n" + strings.Repeat("X-Pad: 1234567890\r\n", 4000) + "\r\n"
	if got := send(big); !strings.Contains(got, "400 Bad Request") {
		t.Fatalf("oversized headers response = %q", got)
	}
	if _, _, _, ok := splitRequestLine("GET / HTTP/1.1\r\n"); !ok {
		t.Fatal("splitRequestLine valid failed")
	}
	if _, _, _, ok := splitRequestLine("GET"); ok {
		t.Fatal("splitRequestLine short should fail")
	}
	if statusMessage(418) != "Status 418" {
		t.Fatalf("statusMessage fallback = %q", statusMessage(418))
	}
}

func TestSecurityMiscBranches(t *testing.T) {
	var nilVS *viewSecurity
	if !nilVS.allows("anything") || nilVS.grantsFor("x") != nil {
		t.Fatal("nil viewSecurity allow helpers mismatch")
	}
	vs := &viewSecurity{strict: true, grants: map[string][]PermissionGrant{
		"*": {{Identifier: "*"}},
		"a": {{Identifier: "a"}},
	}}
	if !vs.allows("anything") || vs.grantsFor("a") == nil || vs.grantsFor("none") == nil {
		t.Fatal("wildcard grants mismatch")
	}
	sec := Security{Strict: true, Capabilities: []Capability{{
		Windows:     []string{"main"},
		Platforms:   []string{"linux", "freebsd", "netbsd", "darwin", "windows"},
		Permissions: []PermissionGrant{{Identifier: "events"}, {Identifier: "x"}},
	}}}
	vs2, err := resolveViewSecurity(&appSetup{Security: sec, Debug: true}, &View{Label: "main"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !vs2.eventsAllowed() || !vs2.allows("x") {
		t.Fatal("resolved grants missing")
	}
	if !capabilityMatches(Capability{Windows: []string{"ma*"}}, "main", "linux") {
		t.Fatal("capabilityMatches wildcard failed")
	}
	if capabilityMatches(Capability{Windows: []string{"main"}, Platforms: []string{"windows"}}, "main", "linux") {
		t.Fatal("capabilityMatches platform mismatch should fail")
	}
	if capabilityMatches(Capability{}, "main", "linux") {
		t.Fatal("capabilityMatches empty capability should fail")
	}
	if got := originOf("https://Example.com:443/path"); got != "https://example.com" {
		t.Fatalf("originOf = %q", got)
	}
	for _, bad := range []string{"ftp://x", "http://u:p@x", "http://x?q=1", "http://x#f", "http://x/path"} {
		if _, err := normalizeOrigin(bad); err == nil {
			t.Errorf("normalizeOrigin(%q) should fail", bad)
		}
	}
	if _, err := normalizeOrigin("://bad"); err == nil {
		t.Fatal("normalizeOrigin invalid should fail")
	}
	if originOf("not a url") != "" {
		t.Fatal("originOf invalid should be empty")
	}
}

func TestUnixAppExtraMisc(t *testing.T) {
	// Reveal error and success paths.
	a := &App{Name: "Reveal"}
	if err := a.Reveal(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("Reveal missing path should fail")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	file := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.Reveal(file); err != nil {
		t.Fatalf("Reveal file: %v", err)
	}
	if err := openURL("https://example.com"); err != nil {
		t.Fatalf("openURL: %v", err)
	}

	// Wait with a tray fails cleanly when no session bus is available.
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/appkit-test-bus")
	if err := (&App{Name: "Wait Systray", Systray: &systray.Config{}}).Wait(); err == nil {
		t.Fatal("Wait with unavailable tray bus should fail")
	}
	if err := (*App)(nil).Wait(); err == nil {
		t.Fatal("nil App.Wait should fail")
	}
	s := &appRuntime{}
	s.engineOnce.Do(func() { s.engineErr = errors.New("engine broken") })
	if err := (&App{}).start(s); err == nil {
		t.Fatal("start should surface ensureEngine errors")
	}

	// startIcons with a non-nil webview dispatches the icon install.
	syncIdleStub(t)
	setVar(t, &gtk4, true)
	setVar(t, &haveGdkIcons, false)
	setVar(t, &haveX11Icons, false)
	s2 := &appRuntime{cfg: appSetup{Name: "Icons", Systray: &systray.Config{}, Icon: embeddedIcon}}
	s2.startIcons(&webview{})
	<-s2.iconsReady

	// App icon Wayland/GTK3 path and helper edges.
	oldWayland := os.Getenv("WAYLAND_DISPLAY")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	setVar(t, &gtk4, false)
	setVar(t, &gdkPixbufNewFromData, nil)
	setVar(t, &gtkWindowSetDefaultIcon, nil)
	if err := setAppIcon(embeddedIcon, "Coverage App"); err != nil {
		t.Fatalf("setAppIcon wayland path: %v", err)
	}
	_ = oldWayland
	if got := installWaylandAppID("Bad Size", image.NewNRGBA(image.Rect(0, 0, 10, 5))); got != "" {
		t.Fatalf("installWaylandAppID non-square = %q", got)
	}
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "")
	if got := installWaylandAppID("No Home", image.NewNRGBA(image.Rect(0, 0, 4, 4))); got != "" {
		t.Fatalf("installWaylandAppID with no home = %q", got)
	}
	if got := quoteDesktopValue(""); got != `""` {
		t.Fatal("quoteDesktopValue empty")
	}
	if got := quoteDesktopValue("plain"); got != "plain" {
		t.Fatal("quoteDesktopValue plain")
	}
	if got := quoteDesktopValue(`a "b"`); got == `a "b"` {
		t.Fatal("quoteDesktopValue quoting")
	}
	if err := validateExecToken("ok\t x"); err != nil {
		t.Fatal(err)
	}
	if err := validateExecToken("bad\n"); err == nil {
		t.Fatal("validateExecToken newline should fail")
	}
	_ = detectGPU("not-nvidia")
	if _, err := writeFileIfDifferent(filepath.Join(file, "child"), []byte("x")); err == nil {
		t.Fatal("writeFileIfDifferent under a file should fail")
	}
	pruneStaleIconSizes(t.TempDir(), "id", []int{64})
	if err := os.WriteFile(filepath.Join(t.TempDir(), "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Autostart validation and error branches.
	ad := &xdgAutostart{name: "demo"}
	if err := ad.enable("bad\x01id", nil); err == nil {
		t.Fatal("enable invalid identifier should fail")
	}
	if err := ad.enable("ok", []string{"bad\n"}); err == nil {
		t.Fatal("enable invalid argument should fail")
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "cfg"))
	if err := ad.enable("ok", []string{"arg"}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if enabled, path, backend := ad.status(); !enabled || path == "" || backend == "" {
		t.Fatalf("status = %v %q %q", enabled, path, backend)
	}
	if err := ad.disable(); err != nil {
		t.Fatal(err)
	}
	if err := ad.disable(); err != nil {
		t.Fatal(err)
	}
	// findDesktopFile with a non-directory autostart path returns an error.
	cfg := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cfg, "autostart"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(cfg, "autostart")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "autostart"), []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", cfg)
	if err := ad.disable(); err == nil {
		t.Fatal("disable with autostart path as file should fail")
	}
	_ = time.Now()
}
