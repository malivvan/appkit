package appkit

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestContentTypeByName(t *testing.T) {
	cases := map[string]string{
		"index.html":  "text/html; charset=utf-8",
		"page.HTM":    "text/html; charset=utf-8",
		"app.css":     "text/css; charset=utf-8",
		"a.js":        "application/javascript; charset=utf-8",
		"a.mjs":       "application/javascript; charset=utf-8",
		"data.json":   "application/json; charset=utf-8",
		"readme.txt":  "text/plain; charset=utf-8",
		"icon.svg":    "image/svg+xml",
		"img.png":     "image/png",
		"img.jpg":     "image/jpeg",
		"img.jpeg":    "image/jpeg",
		"img.gif":     "image/gif",
		"favicon.ico": "image/x-icon",
		"font.woff":   "font/woff",
		"font.woff2":  "font/woff2",
		"app.wasm":    "application/wasm",
		"unknown.bin": "application/octet-stream",
		"":            "application/octet-stream",
	}
	for name, want := range cases {
		if got := contentTypeByName(name); got != want {
			t.Errorf("contentTypeByName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSecurityVersionHelpers(t *testing.T) {
	if err := checkMinimumWebViewVersion(Security{}); err != nil {
		t.Fatalf("empty MinWebViewVersion: %v", err)
	}
	if err := checkMinimumWebViewVersion(Security{MinWebViewVersion: "not a version"}); err == nil {
		t.Fatal("invalid MinWebViewVersion should fail")
	}
	if err := checkMinimumWebViewVersion(Security{MinWebViewVersion: "1.2.3"}); err != nil {
		t.Fatalf("valid MinWebViewVersion on Linux/BSD: %v", err)
	}
	for _, bad := range []string{"1.x", "1.-1", ""} {
		if _, err := parseVersionParts(bad); err == nil {
			t.Errorf("parseVersionParts(%q) should fail", bad)
		}
	}
	if compareVersions([]int{1, 2}, []int{1, 2, 0}) != 0 {
		t.Fatal("compareVersions trailing zero mismatch")
	}
	if compareVersions([]int{1, 2, 0}, []int{1, 2}) != 0 {
		t.Fatal("compareVersions trailing zero mismatch (reversed)")
	}
	if compareVersions([]int{1, 9}, []int{1, 10}) >= 0 {
		t.Fatal("compareVersions numeric order mismatch")
	}
	if compareVersions([]int{2}, []int{1, 9}) <= 0 {
		t.Fatal("compareVersions major mismatch")
	}
	if !strings.Contains(buildCSPMetaScript("default-src 'self'"), "Content-Security-Policy") {
		t.Fatal("buildCSPMetaScript missing CSP meta")
	}
	if viewCSP(&View{}) != "" {
		t.Fatal("viewCSP on unsecured view should be empty")
	}
	if got := sortedKeys(map[string]int{"b": 2, "a": 1}); len(got) != 2 || got[0] != "a" {
		t.Fatalf("sortedKeys = %v", got)
	}
}

type fakeEventsEngine struct {
	initJS string
	bound  map[string]any
	err    error
}

func (f *fakeEventsEngine) Init(js string) { f.initJS = js }
func (f *fakeEventsEngine) Bind(name string, vals ...any) error {
	if f.err != nil {
		return f.err
	}
	if f.bound == nil {
		f.bound = map[string]any{}
	}
	f.bound[name] = vals
	return nil
}
func (f *fakeEventsEngine) Dispatch(func()) {}
func (f *fakeEventsEngine) Eval(string)     {}

func TestEventsInstallBridgeStub(t *testing.T) {
	eng := &fakeEventsEngine{}
	ev, err := installEvents(eng, "customEvents")
	if err != nil {
		t.Fatal(err)
	}
	if ev.global != "customEvents" || !strings.Contains(eng.initJS, "customEvents") {
		t.Fatalf("installEvents global=%q js=%q", ev.global, eng.initJS)
	}
	if _, ok := eng.bound[eventsBindName]; !ok {
		t.Fatalf("events bridge binding %q not installed", eventsBindName)
	}
	eng2 := &fakeEventsEngine{}
	ev2, err := installEvents(eng2, "")
	if err != nil || ev2.global != "events" {
		t.Fatalf("default installEvents = %+v, %v", ev2, err)
	}
	eng3 := &fakeEventsEngine{err: errors.New("bind failed")}
	if _, err := installEvents(eng3, ""); err == nil {
		t.Fatal("installEvents should surface Bind errors")
	}

	// View-level event helpers with no engine and with a stub engine.
	v := &View{}
	cancel := v.On("x", func(...json.RawMessage) {})
	cancel()
	v.Off("x")
	if err := v.Emit("x"); err == nil {
		t.Fatal("Emit on an unshown view should fail")
	}
	w := &webview{events: ev}
	wow := &webview{}
	off := wow.On("x", nil)
	off()
	wow.Off("x")
	if err := wow.Emit("x"); err == nil {
		t.Fatal("Emit without an events bridge should fail")
	}
	_ = w
}

func TestLoopbackServerValidationAndLifecycle(t *testing.T) {
	for _, addr := range []string{"bad-address", "0.0.0.0:0", "example.com:0"} {
		if ln, err := listenLocalServer(addr); err == nil {
			_ = ln.Close()
			t.Errorf("listenLocalServer(%q) should be rejected", addr)
		}
	}
	ln, err := listenLocalServer("")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
	if _, _, err := startLocalServer(nil); err == nil {
		t.Fatal("startLocalServer(nil) should fail")
	}
	s, base, err := startLocalServerWithCSP(func(req *contentRequest) *contentResponse {
		return &contentResponse{Body: []byte("ok"), MIME: "text/plain"}
	}, "default-src 'self'")
	if err != nil {
		t.Fatal(err)
	}
	if base == "" || s.base != base {
		t.Fatalf("loopback base = %q", base)
	}
	s.keepAlive()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if !s.isClosed() {
		t.Fatal("server should report closed")
	}
}
