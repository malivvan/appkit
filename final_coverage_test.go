//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestFinalUnixHelperBranches(t *testing.T) {
	if got := quoteDesktopValue(""); got != `""` {
		t.Fatalf("quoteDesktopValue(empty) = %q", got)
	}
	if got := quoteDesktopValue("plain/path"); got != "plain/path" {
		t.Fatalf("quoteDesktopValue(plain) = %q", got)
	}
	if got := quoteDesktopValue("a \"b\" c"); got == "a \"b\" c" || got == "" {
		t.Fatalf("quoteDesktopValue(quoted) = %q", got)
	}
	if err := validateExecToken("ok\t value"); err != nil {
		t.Fatalf("validateExecToken spaces/tabs: %v", err)
	}
	if err := validateExecToken("bad\n"); err == nil {
		t.Fatal("validateExecToken newline should fail")
	}
	_ = detectGPU("not-nvidia")
	_ = detectGPU("nvidia")

	dir := t.TempDir()
	targetDir := filepath.Join(dir, "existing-dir")
	if err := os.Mkdir(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := atomicWriteFile(targetDir, []byte("data"), 0o644); err == nil {
		t.Fatal("atomicWriteFile over an existing directory should fail")
	}

	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	if err := (&xdgAutostart{name: "app"}).disable(); err != nil {
		t.Fatalf("disable with no desktop file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "not-a-dir"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "not-a-dir"))
	if _, err := (&xdgAutostart{name: "app"}).autostartDir(); err == nil {
		// autostartDir itself does not fail here; findDesktopFile does when used.
		_ = (&xdgAutostart{name: "app"}).disable()
	}
}

func TestFinalContentAndSecurityHelpers(t *testing.T) {
	if got := contentMIME(&contentResponse{}); got != "application/octet-stream" {
		t.Fatalf("contentMIME default = %q", got)
	}
	if got := contentMIME(&contentResponse{MIME: "text/plain"}); got != "text/plain" {
		t.Fatalf("contentMIME explicit = %q", got)
	}
	closeLoopbackServer(nil)
	var nilSec *viewSecurity
	if !nilSec.eventsAllowed() {
		t.Fatal("nil security policy should allow events")
	}
	strict := &viewSecurity{strict: true, grants: map[string][]PermissionGrant{}}
	if strict.eventsAllowed() {
		t.Fatal("strict policy without grants should deny events")
	}
	strict.grants[eventsBindName] = []PermissionGrant{{}}
	if !strict.eventsAllowed() {
		t.Fatal("strict policy granting events should allow them")
	}
	w := &webview{contentOrigin: "app://"}
	if !w.isContentURL("app://app/index.html") {
		t.Fatal("scheme-only content origin should match app:// URLs")
	}
	if w.isContentURL("not a url") {
		t.Fatal("malformed URL should not be a content URL")
	}
	w2 := &webview{contentOrigin: "https://appkit.localhost"}
	if !w2.isContentURL("https://appkit.localhost/index.html") {
		t.Fatal("host origin should match its content URL")
	}
	if w2.isContentURL("https://other.localhost/index.html") {
		t.Fatal("different host must not match")
	}
	if viewCSP(&View{sec: &viewSecurity{csp: "default-src 'self'"}}) != "default-src 'self'" {
		t.Fatal("viewCSP did not return the resolved policy")
	}

	old := activeRuntime.Swap(nil)
	t.Cleanup(func() { activeRuntime.Store(old) })
	s := &appRuntime{}
	if srv, err := s.startContentServer(nil); srv != nil || err != nil {
		t.Fatalf("startContentServer without FS = %v, %v", srv, err)
	}
	base, srv, err := contentRootFor(&View{}, false)
	if err != nil || base != "" || srv != nil {
		t.Fatalf("contentRootFor without runtime = %q %v %v", base, srv, err)
	}
	s.cfg.FS = fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<p>ok</p>")}}
	activeRuntime.Store(s)
	base, srv, err = contentRootFor(&View{}, false)
	if err != nil || base != "" || srv != nil {
		t.Fatalf("contentRootFor non-HTTP = %q %v %v", base, srv, err)
	}
	base, srv, err = contentRootFor(&View{}, true)
	if err != nil || base == "" || srv == nil {
		t.Fatalf("contentRootFor loopback = %q %v %v", base, srv, err)
	}
	closeLoopbackServer(srv)
}
