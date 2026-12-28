package appkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

func finalSwap[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

type finalAutostartDriver struct{ enabled, disabled bool }

func (d *finalAutostartDriver) enable(id string, args []string) error { d.enabled = true; return nil }
func (d *finalAutostartDriver) disable() error                        { d.disabled = true; return nil }
func (d *finalAutostartDriver) status() (bool, string, string) {
	return d.enabled, "/tmp/x", autostartBackendXDGAutostart
}

func TestFinalAutostartBranches(t *testing.T) {
	if err := validateAutostartLabel(""); err != nil {
		t.Fatalf("validateAutostartLabel empty: %v", err)
	}
	d := &finalAutostartDriver{}
	a := &Autostart{cfg: appSetup{ID: "bad id!"}, impl: d}
	if err := a.Enable(); err == nil {
		t.Fatal("Enable with invalid ID should error")
	}
	if d.enabled {
		t.Fatal("invalid ID should not call enable")
	}
}

func TestFinalSecurityBranches(t *testing.T) {
	(&webview{}).revokeBridge()

	w := &webview{security: &viewSecurity{strict: true, grants: map[string][]PermissionGrant{}}}
	if d := w.decideNavigation("http://[::1"); d != navBlockRevoke {
		t.Fatalf("decideNavigation invalid URL = %v", d)
	}
	if (&webview{}).isContentURL("https://example.com") {
		t.Fatal("empty origin must not match content URL")
	}
	if err := validateCapability(Capability{Windows: []string{""}}); err == nil {
		t.Fatal("empty window glob should error")
	}
	if err := validatePermissionGrant(PermissionGrant{Identifier: "x", Deny: []ScopeGlob{"bad\x00"}}); err == nil {
		t.Fatal("invalid deny glob should error")
	}
	if _, err := parseVersionParts("1."); err == nil {
		t.Fatal("parseVersionParts should reject trailing dot")
	}
}

func TestFinalBindCoreBranches(t *testing.T) {
	if _, _, ok := asFuncPair([2]any{(func())(nil), func(int) {}}); ok {
		t.Fatal("nil funcs must not be an accessor")
	}
	if _, err := newAccessorBinding(1, nil); err == nil || !strings.Contains(err.Error(), "getter") {
		t.Fatalf("newAccessorBinding bad getter = %v", err)
	}
	if _, err := newAccessorBinding(func() int { return 1 }, 1); err == nil || !strings.Contains(err.Error(), "setter") {
		t.Fatalf("newAccessorBinding bad setter = %v", err)
	}
	replaceBindings(map[string]binding{}, nil)

	w := &webview{security: &viewSecurity{strict: true, grants: map[string][]PermissionGrant{}}}
	RegisterScope("final_scope", []int{0}, nil)
	t.Cleanup(func() {
		scopeMu.Lock()
		delete(scopeRegistry, "final_scope")
		delete(scopeRegistry, "final_url_scope")
		scopeMu.Unlock()
	})
	if err := w.checkScope("final_scope", []byte("not-json")); err == nil {
		t.Fatal("checkScope invalid params should error")
	}
	if err := w.checkScope("final_scope", []byte(`["/x"]`)); err == nil {
		t.Fatal("checkScope without grants should error")
	}
	w.security.grants["final_url_scope"] = []PermissionGrant{{Identifier: "final_url_scope"}}
	RegisterScope("final_url_scope", nil, []int{0})
	if err := w.checkScope("final_url_scope", []byte(`[]`)); err == nil {
		t.Fatal("checkScope missing url arg should error")
	}
	if _, err := scopeArgString(nil, 0); err == nil {
		t.Fatal("scopeArgString missing arg should error")
	}
	if !grantAllowsURL(PermissionGrant{}, "https://example.com/x") {
		t.Fatal("grantAllowsURL with no allow/deny should allow")
	}
	if !matchPathGlob("**/**/x", "a/b/x") {
		t.Fatal("consecutive ** should collapse")
	}
	u, _ := url.Parse("https://example.com")
	if !matchURLPattern("https://example.com", u) {
		t.Fatal("default URL path patterns should match")
	}
	if matchHostGlob("[", "a") {
		t.Fatal("invalid host pattern should not match")
	}
	if err := validateScopeGlob(ScopeGlob("https://example.com/[a")); err == nil {
		t.Fatal("invalid URL path glob should error")
	}
}

func TestFinalBindBridgeAndEventsBranches(t *testing.T) {
	if got := joinScripts("var a=1", "", "var b=2"); got != "var a=1;\nvar b=2;" {
		t.Fatalf("joinScripts = %q", got)
	}
	if status, res := callBinding(func(id string, params json.RawMessage) (any, error) {
		return nil, errors.New("boom")
	}, "1", nil); status != -1 || !strings.Contains(res, "boom") {
		t.Fatalf("callBinding error = %d %s", status, res)
	}
	if status, res := callBinding(func(id string, params json.RawMessage) (any, error) {
		return make(chan int), nil
	}, "1", nil); status != -1 || !strings.Contains(res, "json") {
		t.Fatalf("callBinding marshal error = %d %s", status, res)
	}

	w := &webview{events: &events{}}
	if err := w.installEvents(); err != nil {
		t.Fatalf("installEvents with existing events: %v", err)
	}
	w2 := &webview{bindings: map[string]binding{}, security: &viewSecurity{strict: true, grants: map[string][]PermissionGrant{}}}
	if err := w2.installEvents(); err == nil {
		t.Fatal("installEvents should fail when binding is denied")
	}
}

func TestFinalPermissionsBranches(t *testing.T) {
	bad := Permissions{"bogus"}
	if _, err := bad.UseFeaturesXML(); err == nil {
		t.Fatal("UseFeaturesXML should reject unknown keys")
	}
	plain := Permissions{"internet"}
	if xml, err := plain.UseFeaturesXML(); err != nil || xml != "" {
		t.Fatalf("UseFeaturesXML no features = %q, %v", xml, err)
	}
}

func TestFinalContentAndIconBranches(t *testing.T) {
	root := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<p>hi</p>")}}
	serve := fsContentFunc(root, nil)
	if serve == nil {
		t.Fatal("fsContentFunc returned nil")
	}
	if resp := serve(&contentRequest{URL: "http://[::1"}); resp != nil {
		t.Fatalf("invalid URL should return nil, got %+v", resp)
	}
	if resp := serve(&contentRequest{URL: "app://x/%00"}); resp != nil {
		t.Fatalf("NUL path should return nil, got %+v", resp)
	}
	if got := resolveAppURL("http://localhost:1", "app://%zz"); got != "app://%zz" {
		t.Fatalf("resolveAppURL invalid = %q", got)
	}
	if scaleIconPNG(nil, 4) != nil {
		t.Fatal("scaleIconPNG invalid data should be nil")
	}
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if got := scaleIconPNG(data[:40], 4); got != nil {
		t.Fatal("truncated PNG should fail to decode")
	}
	if got := scaleIconPNG(data, 8); len(got) == 0 {
		t.Fatal("upscaled PNG should encode")
	}
	if got := downscaleIcon(img, 8); got == nil {
		t.Fatal("downscaleIcon upscale returned nil")
	}
}

func TestFinalAppInstanceBranches(t *testing.T) {
	if rel, err := claimPrimaryInstance(&appSetup{}); err != nil || rel == nil {
		t.Fatalf("claimPrimaryInstance no Exec = %T, %v", rel, err)
	} else {
		rel()
	}
	if !wantsNewInstance([]string{"--new-instance"}) || wantsNewInstance([]string{"x"}) {
		t.Fatal("wantsNewInstance mismatch")
	}
}

func TestFinalAppCoreBranches(t *testing.T) {
	if err := (*App)(nil).Open("https://example.com"); err == nil {
		t.Fatal("nil App Open should error")
	}
	if err := (*App)(nil).Reveal("/tmp"); err == nil {
		t.Fatal("nil App Reveal should error")
	}
	if err := checkURLScheme("http://[::1"); err == nil {
		t.Fatal("checkURLScheme invalid URL should error")
	}
	if err := (&App{Exec: func([]string) {}}).Wait(); err == nil {
		t.Fatal("Wait without ID should error")
	}
	if err := (&App{Exec: func([]string) {}}).Show(&View{}); err == nil {
		t.Fatal("Show without ID should error")
	}
}

func TestFinalViewCoreBranches(t *testing.T) {
	if err := (*App)(nil).showInitialView(&View{}); err == nil {
		t.Fatal("showInitialView on nil App should error")
	}
}

func TestFinalLoopbackBranches(t *testing.T) {
	serve := func(r *contentRequest) *contentResponse {
		return &contentResponse{Body: []byte("ok"), MIME: "text/plain"}
	}
	// Start/close a real listener (covers timer setup).
	srv, _, err := startLocalServerWithCSP(serve, "")
	if err != nil {
		t.Fatalf("startLocalServerWithCSP: %v", err)
	}
	_ = srv.Close()

	// listenLocalServer with an already-bound port errors.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if _, err := listenLocalServer(ln.Addr().String()); err == nil {
		t.Fatal("listenLocalServer on busy port should error")
	}

	// Close with active connection.
	srv2, _, err := startLocalServerWithCSP(serve, "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", strings.TrimPrefix(srv2.base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n")); err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	_ = srv2.Close()

	// Direct serveConn branches over net.Pipe.
	runConn := func(input string, closeEarly bool) {
		client, server := net.Pipe()
		s := &localServer{conns: map[net.Conn]struct{}{}, timer: nil}
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer server.Close()
			s.serveConn(server, serve)
		}()
		if input != "" {
			go func() { _, _ = client.Write([]byte(input)) }()
		}
		if closeEarly {
			_ = client.Close()
		} else {
			go io.Copy(io.Discard, client)
		}
		<-done
		_ = client.Close()
	}
	runConn("", true)                        // read error
	runConn("GET / HTTP/1.1\r\n", true)      // header read error
	runConn("GET / HTTP/1.1\r\n\r\n", false) // default host localhost
	runConn("GET / HTTP/1.1\r\nHost: x\r\n\r\n", false)
}

var _ = sync.WaitGroup{}
