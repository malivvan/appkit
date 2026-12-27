package appkit

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestValidateSecurity(t *testing.T) {
	valid := Security{
		CSP:            "default-src 'self'",
		AllowedOrigins: []string{"https://example.com", "http://localhost:8080/"},
		Capabilities: []Capability{{
			Windows:     []string{"main", "settings-*"},
			Platforms:   []string{"linux", "android"},
			Permissions: []PermissionGrant{{Identifier: "fs.read", Allow: []ScopeGlob{"$APPCONFIG/**"}, Deny: []ScopeGlob{"$APPCONFIG/secrets/**"}}},
		}},
		MinWebViewVersion: "120.0.0",
	}
	if err := validateSecurity(valid); err != nil {
		t.Fatalf("valid security rejected: %v", err)
	}
	if err := validateSecurity(Security{}); err != nil {
		t.Fatalf("zero security rejected: %v", err)
	}
	capSec := func(cap Capability) Security {
		return Security{Capabilities: []Capability{cap}}
	}
	permSec := func(perm PermissionGrant) Security {
		return capSec(Capability{Windows: []string{"*"}, Permissions: []PermissionGrant{perm}})
	}
	bad := []struct {
		name string
		sec  Security
	}{
		{"csp newline", Security{CSP: "default-src 'self'\r\nX: y"}},
		{"bad origin scheme", Security{AllowedOrigins: []string{"ftp://example.com"}}},
		{"origin with path", Security{AllowedOrigins: []string{"https://example.com/x"}}},
		{"empty windows", capSec(Capability{})},
		{"bad window glob", capSec(Capability{Windows: []string{"[bad"}})},
		{"unknown platform", capSec(Capability{Windows: []string{"*"}, Platforms: []string{"plan9"}})},
		{"empty identifier", permSec(PermissionGrant{})},
		{"bad binding name", permSec(PermissionGrant{Identifier: "a..b"})},
		{"bad scope glob", permSec(PermissionGrant{Identifier: "x", Allow: []ScopeGlob{"$HOME/[bad"}})},
		{"bad url glob", permSec(PermissionGrant{Identifier: "x", Allow: []ScopeGlob{"ftp://x/*"}})},
		{"bad min version", Security{MinWebViewVersion: "not-a-version"}},
	}
	for _, tc := range bad {
		if err := validateSecurity(tc.sec); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
}

func testSetup(sec Security) *appSetup {
	return &appSetup{Name: "testapp", Security: sec}
}

func TestResolveViewSecurityDefaultDeny(t *testing.T) {
	cfg := testSetup(Security{Strict: true})
	vs, err := resolveViewSecurity(cfg, &View{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if vs.label != "view-1" {
		t.Fatalf("label = %q, want view-1", vs.label)
	}
	if vs.allows("demoAdd") {
		t.Fatal("strict view with no capabilities must not allow bindings")
	}
	if vs.eventsAllowed() {
		t.Fatal("strict view with no capabilities must not allow events")
	}
	if !vs.bridgeOn.Load() {
		t.Fatal("bridge should start enabled")
	}
	if len(vs.session) < 32 {
		t.Fatalf("session token too short: %q", vs.session)
	}
}

func TestCapabilityGlobAndPlatformMatching(t *testing.T) {
	otherPlatform := "windows"
	if runtime.GOOS == "windows" {
		otherPlatform = "linux"
	}
	sec := Security{
		Strict: true,
		Capabilities: []Capability{
			{Windows: []string{"main"}, Permissions: []PermissionGrant{{Identifier: "demoAdd"}}},
			{Windows: []string{"settings-*"}, Permissions: []PermissionGrant{{Identifier: "settings.save"}}},
			{Windows: []string{"*"}, Platforms: []string{otherPlatform}, Permissions: []PermissionGrant{{Identifier: "never.here"}}},
		},
	}
	main := &View{Label: "main"}
	vs, err := resolveViewSecurity(testSetup(sec), main, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !vs.allows("demoAdd") || vs.allows("settings.save") || vs.allows("never.here") {
		t.Fatalf("main grants wrong: %+v", vs.grants)
	}
	settings := &View{Label: "settings-1"}
	vs2, err := resolveViewSecurity(testSetup(sec), settings, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !vs2.allows("settings.save") || vs2.allows("demoAdd") {
		t.Fatalf("settings grants wrong: %+v", vs2.grants)
	}
}

func TestWildcardAndEventsGrants(t *testing.T) {
	sec := Security{
		Strict: true,
		Capabilities: []Capability{
			{Windows: []string{"*"}, Permissions: []PermissionGrant{{Identifier: "*"}}},
		},
	}
	vs, err := resolveViewSecurity(testSetup(sec), &View{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !vs.allows("a") || !vs.allows("b") || !vs.eventsAllowed() {
		t.Fatalf("wildcard grant should allow everything: %+v", vs.grants)
	}
	sec2 := Security{
		Strict: true,
		Capabilities: []Capability{
			{Windows: []string{"main"}, Permissions: []PermissionGrant{{Identifier: "events"}, {Identifier: "a"}}},
		},
	}
	vs2, err := resolveViewSecurity(testSetup(sec2), &View{Label: "main"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !vs2.allows("a") || vs2.allows("b") || !vs2.eventsAllowed() {
		t.Fatalf("explicit grants wrong: %+v", vs2.grants)
	}
}

func TestFilterBindingsForSecurity(t *testing.T) {
	vs, err := resolveViewSecurity(testSetup(Security{
		Strict:       true,
		Capabilities: []Capability{{Windows: []string{"main"}, Permissions: []PermissionGrant{{Identifier: "a"}}}},
	}), &View{Label: "main"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	binds := []bindItem{{name: "a"}, {name: "b"}, {name: "c"}}
	unbinds := []string{"a", "b"}
	gotBinds, gotUnbinds := filterBindingsForSecurity(vs, binds, unbinds)
	if len(gotBinds) != 1 || gotBinds[0].name != "a" {
		t.Fatalf("filtered binds = %+v", gotBinds)
	}
	if len(gotUnbinds) != 1 || gotUnbinds[0] != "a" {
		t.Fatalf("filtered unbinds = %v", gotUnbinds)
	}
	// Non-strict leaves everything untouched.
	legacy := &viewSecurity{}
	if b, u := filterBindingsForSecurity(legacy, binds, unbinds); len(b) != 3 || len(u) != 2 {
		t.Fatalf("legacy filter changed bindings: %v %v", b, u)
	}
}

func TestAuthorizeBindAndRevokeBridge(t *testing.T) {
	vs, err := resolveViewSecurity(testSetup(Security{
		Strict:       true,
		Capabilities: []Capability{{Windows: []string{"main"}, Permissions: []PermissionGrant{{Identifier: "a"}}}},
	}), &View{Label: "main"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	w := &webview{security: vs, bindings: map[string]binding{"a": {name: "a"}}}
	if err := w.authorizeBind("a"); err != nil {
		t.Fatalf("authorizeBind(a) = %v", err)
	}
	if err := w.authorizeBind("b"); err == nil {
		t.Fatal("authorizeBind(b) should fail")
	}
	if !w.bridgeAllowed() || !w.sessionOK(vs.session) {
		t.Fatal("fresh strict view should allow session and bridge")
	}
	if w.sessionOK("wrong") {
		t.Fatal("wrong session accepted")
	}
	w.revokeBridge()
	if w.bridgeAllowed() {
		t.Fatal("bridge still allowed after revoke")
	}
	if len(w.bindings) != 0 {
		t.Fatalf("bindings not cleared: %+v", w.bindings)
	}
}

func TestDecideNavigation(t *testing.T) {
	oldOpen := openExternalURL
	var opened []string
	openExternalURL = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { openExternalURL = oldOpen })

	vs, err := resolveViewSecurity(testSetup(Security{
		Strict:         true,
		AllowedOrigins: []string{"https://docs.example.com"},
	}), &View{Label: "main"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	w := &webview{security: vs, contentOrigin: "app://", bindings: map[string]binding{}}

	if d := w.decideNavigation("app://app/index.html"); d != navAllow {
		t.Fatalf("content URL decision = %v, want allow", d)
	}
	if d := w.decideNavigation("https://evil.example/"); d != navBlockRevoke {
		t.Fatalf("foreign URL decision = %v, want block+revoke", d)
	}
	if w.bridgeAllowed() {
		t.Fatal("foreign navigation did not revoke bridge")
	}

	// Reset for allow-listed external origin.
	vs.bridgeOn.Store(true)
	if d := w.decideNavigation("https://docs.example.com/guide"); d != navBlock {
		t.Fatalf("allowed origin decision = %v, want block", d)
	}
	if len(opened) != 1 || opened[0] != "https://docs.example.com/guide" {
		t.Fatalf("opened = %v", opened)
	}
	if !w.bridgeAllowed() {
		t.Fatal("allow-listed external open must not revoke bridge")
	}

	for _, raw := range []string{"javascript:alert(1)", "data:text/html,<script>alert(1)</script>"} {
		vs.bridgeOn.Store(true)
		if d := w.decideNavigation(raw); d != navBlockRevoke {
			t.Errorf("%s decision = %v, want block+revoke", raw, d)
		}
		if w.bridgeAllowed() {
			t.Errorf("%s did not revoke bridge", raw)
		}
	}

	// Non-strict views keep the permissive behaviour.
	legacy := &webview{security: &viewSecurity{}, contentOrigin: "app://"}
	if d := legacy.decideNavigation("https://anything.example/"); d != navAllow {
		t.Fatalf("non-strict decision = %v, want allow", d)
	}
}

func TestCSPMetaScriptAndInitScriptSession(t *testing.T) {
	csp := "default-src 'self'; script-src 'self'"
	script := buildCSPMetaScript(csp)
	if !strings.Contains(script, "Content-Security-Policy") || !strings.Contains(script, jsonQuote(csp)) {
		t.Fatalf("meta script = %s", script)
	}
	session := "deadbeef"
	init := buildInitScriptFor("function(m){}", session)
	if !strings.Contains(init, "window.__appkit_session__ = "+jsonQuote(session)) {
		t.Fatalf("init script missing session:\n%s", init)
	}
	if strings.Contains(buildInitScript("function(m){}"), "window.__appkit_session__ = ") {
		t.Fatal("sessionless init script should not set a session")
	}
}

func TestInitScriptFrameGuardPrecedesSession(t *testing.T) {
	init := buildInitScriptFor("function(m){}", "deadbeef")
	guard := strings.Index(init, initBridgeFrameGuard)
	sess := strings.Index(init, "window.__appkit_session__ = ")
	if guard < 0 {
		t.Fatal("init script must carry the top-frame guard")
	}
	if sess < 0 {
		t.Fatal("init script must carry the session token")
	}
	if guard > sess {
		t.Fatalf("top-frame guard (at %d) must run before the session token (at %d)", guard, sess)
	}
	// The bridge itself is only installed after the guard returns.
	if inst := strings.Index(init, "window.__webview__ = new Webview()"); inst >= 0 && inst < guard {
		t.Fatal("bridge installed before the frame guard")
	}
}

func TestSessionTokenRoundTrip(t *testing.T) {
	vs, err := resolveViewSecurity(testSetup(Security{Strict: true}), &View{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	w := &webview{security: vs}
	if !w.sessionOK(vs.session) {
		t.Fatal("own session rejected")
	}
	if w.sessionOK("") || w.sessionOK(vs.session+"x") {
		t.Fatal("empty/other session accepted")
	}
	legacy := &webview{}
	if !legacy.sessionOK("anything") {
		t.Fatal("legacy view must ignore session")
	}
}

func TestVersionComparison(t *testing.T) {
	cases := []struct {
		a, b        string
		wantCompre  int
		wantInvalid bool
	}{
		{"120.0.0", "120.0.0", 0, false},
		{"119.9.9", "120.0.0", -1, false},
		{"120.0.1", "120.0.0", 1, false},
		{"120.0", "120.0.0", 0, false},
		{"120.0.6099.230", "120.0.0", 1, false},
		{"", "120.0.0", 0, true},
		{"x.y.z", "120.0.0", 0, true},
	}
	for _, tc := range cases {
		a, errA := parseVersionParts(tc.a)
		b, errB := parseVersionParts(tc.b)
		if tc.wantInvalid {
			if errA == nil {
				t.Errorf("%q should be invalid", tc.a)
			}
			continue
		}
		if errA != nil || errB != nil {
			t.Errorf("parse %q/%q: %v / %v", tc.a, tc.b, errA, errB)
			continue
		}
		if got := compareVersions(a, b); got != tc.wantCompre {
			t.Errorf("compare(%q,%q) = %d, want %d", tc.a, tc.b, got, tc.wantCompre)
		}
	}
}

func TestLoopbackCSPHeader(t *testing.T) {
	const csp = "default-src 'self'"
	serve := func(*contentRequest) *contentResponse {
		return &contentResponse{Body: []byte("ok"), MIME: "text/plain"}
	}
	srv, base, err := startLocalServerWithCSP(serve, csp)
	if err != nil {
		t.Fatalf("startLocalServerWithCSP: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	addr := strings.TrimPrefix(base, "http://")
	status, headers, body := loopbackRawGet(t, addr, "/")
	if !strings.HasPrefix(status, "HTTP/1.1 200") || body != "ok" {
		t.Fatalf("GET = %q %q", status, body)
	}
	if got := headers["content-security-policy"]; got != csp {
		t.Fatalf("loopback CSP header = %q, want %q (headers %v)", got, csp, headers)
	}
	// Without CSP configuration the header is absent.
	srv2, base2, err := startLocalServer(serve)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv2.Close() })
	_, headers2, _ := loopbackRawGet(t, strings.TrimPrefix(base2, "http://"), "/")
	if _, ok := headers2["content-security-policy"]; ok {
		t.Fatalf("unexpected CSP header without config: %v", headers2)
	}
}

func TestLoopbackCSPHeaderRawPipe(t *testing.T) {
	// Directly exercise writeResponse's header bytes on a net.Pipe so the
	// header format is asserted independently of the server goroutine.
	c1, c2 := net.Pipe()
	defer func() { _ = c1.Close() }()
	done := make(chan string, 1)
	go func() {
		defer func() { _ = c2.Close() }()
		s := &localServer{csp: "default-src 'self'"}
		s.writeResponse(c2, 200, "text/plain", []byte("hi"), false)
	}()
	go func() {
		buf := make([]byte, 1024)
		_ = c1.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, _ := c1.Read(buf)
		done <- string(buf[:n])
	}()
	out := <-done
	if !strings.Contains(out, "\r\nContent-Security-Policy: default-src 'self'\r\n") {
		t.Fatalf("raw response = %q", out)
	}
}

func TestResolveViewCSPWithDebugOverride(t *testing.T) {
	cfg := &appSetup{Name: "x", Debug: true, Security: Security{CSP: "prod", DevCSP: "dev"}}
	vs, err := resolveViewSecurity(cfg, &View{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if vs.csp != "dev" {
		t.Fatalf("debug CSP = %q, want dev", vs.csp)
	}
	cfg.Debug = false
	vs2, err := resolveViewSecurity(cfg, &View{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if vs2.csp != "prod" {
		t.Fatalf("production CSP = %q, want prod", vs2.csp)
	}
}

func TestOriginHelpers(t *testing.T) {
	if got := originOf("https://Example.COM:443/a/b"); got != "https://example.com" {
		t.Errorf("originOf = %q", got)
	}
	if got := originOf("http://localhost:4123/index.html"); got != "http://localhost:4123" {
		t.Errorf("originOf loopback = %q", got)
	}
	if got, err := normalizeOrigin("https://Docs.Example.com/"); err != nil || got != "https://docs.example.com" {
		t.Errorf("normalizeOrigin = %q, %v", got, err)
	}
}

func TestScopeVarsIncludeAppDirs(t *testing.T) {
	vars := scopeVars("Demo")
	if vars["HOME"] == "" {
		t.Skip("home directory unavailable")
	}
	if filepath.Base(vars["APPCONFIG"]) != slugifyAutostart("Demo") {
		t.Fatalf("APPCONFIG = %q, want slug %q", vars["APPCONFIG"], slugifyAutostart("Demo"))
	}
	// A traversal-shaped App.Name must not escape the config root: the joined
	// app directory is always a single slugified component.
	evil := scopeVars("../../etc")
	if got := filepath.Base(evil["APPCONFIG"]); got != slugifyAutostart("../../etc") || strings.Contains(got, "..") {
		t.Fatalf("APPCONFIG app dir not sanitized: %q (full %q)", got, evil["APPCONFIG"])
	}
	if _, err := os.Stat(vars["HOME"]); err != nil {
		t.Skipf("home %q unavailable: %v", vars["HOME"], err)
	}
}

func TestValidateEventsGlobal(t *testing.T) {
	for _, valid := range []string{"", "events", "myEvents", "_events", "$ev"} {
		if err := validateEventsGlobal(valid); err != nil {
			t.Errorf("validateEventsGlobal(%q) = %v, want nil", valid, err)
		}
	}
	for _, bad := range []string{"events;alert(1)//", "foo bar", "foo.bar", "1events", "a-b"} {
		if err := validateEventsGlobal(bad); err == nil {
			t.Errorf("validateEventsGlobal(%q) = nil, want error", bad)
		}
	}
	// resolveViewSecurity must reject a bad Events name.
	cfg := testSetup(Security{})
	cfg.Events = "bad name"
	if _, err := resolveViewSecurity(cfg, &View{}, 1); err == nil {
		t.Fatal("resolveViewSecurity must reject an invalid App.Events name")
	}
}

func TestCleanContentPath(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"/", "index.html", true},
		{"/index.html", "index.html", true},
		{"/app/../index.html", "index.html", true},
		{"/../../etc/passwd", "etc/passwd", true}, // clamped inside the content root
		{"/a//b.css", "a/b.css", true},
		{"/with\x00nul", "", false},
	}
	for _, tc := range cases {
		got, ok := cleanContentPath(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("cleanContentPath(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
		if ok && strings.Contains(got, "..") {
			t.Errorf("cleanContentPath(%q) = %q still contains ..", tc.in, got)
		}
	}
}

func TestSecurityPolicyAndSessionTokenAccessors(t *testing.T) {
	vs, err := resolveViewSecurity(testSetup(Security{Strict: true}), &View{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	w := &webview{security: vs}
	if got := w.securityPolicy(); got != vs {
		t.Fatal("securityPolicy did not return the view's policy")
	}
	if got := w.sessionToken(); got != vs.session {
		t.Fatalf("sessionToken = %q, want %q", got, vs.session)
	}
	empty := &webview{}
	if empty.securityPolicy() != nil {
		t.Fatal("nil securityPolicy should be nil")
	}
	if empty.sessionToken() != "" {
		t.Fatal("nil sessionToken should be empty")
	}
}

func TestAllowNavigationWrapper(t *testing.T) {
	vs, err := resolveViewSecurity(testSetup(Security{
		Strict:         true,
		AllowedOrigins: []string{"https://docs.example.com"},
	}), &View{Label: "main"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	oldOpen := openExternalURL
	openExternalURL = func(string) error { return nil }
	t.Cleanup(func() { openExternalURL = oldOpen })

	w := &webview{security: vs, contentOrigin: "app://", bindings: map[string]binding{}}
	if !w.allowNavigation("app://app/index.html", true) {
		t.Fatal("content URL must be allowed in place")
	}
	if !w.allowNavigation("about:blank", false) {
		t.Fatal("about:blank must be allowed")
	}
	if w.allowNavigation("javascript:alert(1)", true) {
		t.Fatal("javascript: navigation must be blocked")
	}

	vs2, err := resolveViewSecurity(testSetup(Security{
		Strict:         true,
		AllowedOrigins: []string{"https://docs.example.com"},
	}), &View{Label: "main"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	w2 := &webview{security: vs2, contentOrigin: "app://", bindings: map[string]binding{}}
	if w2.allowNavigation("https://docs.example.com/guide", true) {
		t.Fatal("allow-listed external origin must be cancelled in place")
	}
	if !vs2.bridgeOn.Load() {
		t.Fatal("allow-listed external navigation must not revoke the bridge")
	}
	if !(&webview{}).allowNavigation("https://evil.example/", true) {
		t.Fatal("non-strict view should allow navigation")
	}
}

func TestCheckMinimumWebViewVersion(t *testing.T) {
	if err := checkMinimumWebViewVersion(Security{}); err != nil {
		t.Fatalf("empty MinWebViewVersion should pass: %v", err)
	}
	if err := checkMinimumWebViewVersion(Security{MinWebViewVersion: "not-a-version"}); err == nil {
		t.Fatal("invalid MinWebViewVersion must error")
	}
	if err := checkMinimumWebViewVersion(Security{MinWebViewVersion: "0.0.1"}); err != nil {
		t.Fatalf("floor 0.0.1 should pass: %v", err)
	}
}

func TestAuthorizeBindNonStrict(t *testing.T) {
	if err := (&webview{}).authorizeBind("anything"); err != nil {
		t.Fatalf("non-strict authorizeBind = %v, want nil", err)
	}
	vs, err := resolveViewSecurity(testSetup(Security{Strict: true}), &View{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&webview{security: vs}).authorizeBind("anything"); err == nil {
		t.Fatal("strict view without grants must reject bindings")
	}
}
