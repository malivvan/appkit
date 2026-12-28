//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"errors"
	"image"
	"image/color"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFinalScopeVarsFallbacks(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	vars := scopeVars("Final App")
	if vars["HOME"] != "" || vars["APPCONFIG"] == "" || vars["APPCACHE"] == "" {
		t.Fatalf("scopeVars fallback = %v", vars)
	}
}

func TestFinalResolveScopePathCwdError(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Remove(dir); err != nil {
		t.Skipf("cannot remove cwd: %v", err)
	}
	if _, err := resolveScopePath("relative"); err == nil {
		t.Fatal("resolveScopePath with deleted cwd should error")
	}
	if grantAllowsPath(PermissionGrant{}, "relative", "App") {
		t.Fatal("grantAllowsPath should fail when resolve errors")
	}
	if grantAllowsPath(PermissionGrant{Allow: []ScopeGlob{"relative/*"}}, "relative/x", "App") {
		t.Fatal("grantAllowsPath glob resolve should fail")
	}
}

func TestFinalAppCorePumpAndBackend(t *testing.T) {
	if err := ensureInit(); err != nil {
		t.Skipf("engine init unavailable: %v", err)
	}
	syncIdleStub(t)
	setVar(t, &gMainContextDefault, func() uintptr { return 1 })
	setVar(t, &gMainContextIsOwner, func(ctx uintptr) bool { return true })
	var a *App
	setVar(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool {
		a.Quit()
		return false
	})
	a = &App{Name: "pump"}
	if err := a.Wait(); err != nil {
		t.Fatalf("Wait pump: %v", err)
	}

	old := initErr
	t.Cleanup(func() { initErr = old })
	initErr = errors.New("engine broken")
	b := &App{Name: "backend"}
	if got := b.Backend(); got != "" {
		t.Fatalf("Backend with init error = %q", got)
	}
	initErr = old
}

func TestFinalAppCoreRevealAbsError(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Remove(dir); err != nil {
		t.Skipf("cannot remove cwd: %v", err)
	}
	if err := (&App{}).Reveal("relative"); err == nil {
		t.Fatal("Reveal with deleted cwd should error")
	}
}

func TestFinalLoopbackHeaderAndHostSync(t *testing.T) {
	serve := func(r *contentRequest) *contentResponse {
		return &contentResponse{Body: []byte("ok"), MIME: "text/plain"}
	}
	s := &localServer{conns: map[net.Conn]struct{}{}}
	client, server := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = server.Close() }()
		s.serveConn(server, serve)
	}()
	if _, err := client.Write([]byte("GET / HTTP/1.1\r\n")); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serveConn did not finish after header EOF")
	}

	// No Host header -> default localhost.
	client2, server2 := net.Pipe()
	done2 := make(chan struct{})
	go func() {
		defer close(done2)
		defer func() { _ = server2.Close() }()
		s.serveConn(server2, serve)
	}()
	go func() {
		_, _ = client2.Write([]byte("GET / HTTP/1.1\r\n\r\n"))
	}()
	out, _ := io.ReadAll(client2)
	_ = client2.Close()
	<-done2
	if !strings.Contains(string(out), "ok") {
		t.Fatalf("response = %q", out)
	}
}

func TestFinalAppUnixBranches(t *testing.T) {
	// installWaylandAppID success and error branches.
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	img.SetNRGBA(0, 0, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if id := installWaylandAppID("", img); id != "app" && !strings.Contains(id, "app") {
		t.Fatalf("installWaylandAppID blank name = %q", id)
	}
	// Desktop write error: make applications path a file.
	home2 := t.TempDir()
	t.Setenv("XDG_DATA_HOME", home2)
	if err := os.MkdirAll(filepath.Join(home2, "applications"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(home2, "applications")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home2, "applications"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := installWaylandAppID("Write Error", img); got != "" {
		t.Fatalf("installWaylandAppID desktop error = %q", got)
	}
	// Icon write error: XDG_DATA_HOME points at a file.
	file := filepath.Join(t.TempDir(), "datafile")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", file)
	if got := installWaylandAppID("Icon Error", img); got != "" {
		t.Fatalf("installWaylandAppID icon error = %q", got)
	}
	// Odd-sized and zero-sized images.
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if got := installWaylandAppID("Odd", image.NewNRGBA(image.Rect(0, 0, 8, 4))); got != "" {
		t.Fatalf("installWaylandAppID odd = %q", got)
	}
	if got := installWaylandAppID("Zero", image.NewNRGBA(image.Rect(0, 0, 0, 0))); got != "" {
		t.Fatalf("installWaylandAppID zero = %q", got)
	}
	// xdgDataDir error (HOME and XDG_DATA_HOME empty).
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "")
	if _, err := xdgDataDir(); err == nil {
		t.Fatal("xdgDataDir without HOME should error")
	}
	// refreshDesktopCaches with empty PATH exercises the continue branch.
	t.Setenv("PATH", "")
	refreshDesktopCaches()

	// writeFileIfDifferent write error (target is a directory).
	dirTarget := t.TempDir()
	if _, err := writeFileIfDifferent(dirTarget, []byte("x")); err == nil {
		t.Fatal("writeFileIfDifferent directory target should error")
	}
	// encodePNGImage success path.
	if len(encodePNGImage(img)) == 0 {
		t.Fatal("encodePNGImage failed")
	}
	// desktopEntry empty app name fallback.
	if s := desktopEntry("", "/usr/bin/foo", []string{"--x"}); !strings.Contains(s, "Name=foo") {
		t.Fatalf("desktopEntry fallback = %q", s)
	}
}

func TestFinalAutostartUnixErrors(t *testing.T) {
	// HOME unset & XDG_CONFIG_HOME empty -> autostartDir error for all callers.
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	a := &xdgAutostart{name: "A"}
	if err := a.enable("id", nil); err == nil {
		t.Fatal("enable without HOME should error")
	}
	if err := a.disable(); err == nil {
		t.Fatal("disable without HOME should error")
	}
	if enabled, _, _ := a.status(); enabled {
		t.Fatal("status without HOME should be false")
	}
	if _, err := a.autostartDir(); err == nil {
		t.Fatal("autostartDir without HOME should error")
	}

	// MkdirAll failure: XDG_CONFIG_HOME points to a file.
	base := t.TempDir()
	file := filepath.Join(base, "cfgfile")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", file)
	t.Setenv("HOME", base)
	if err := a.enable("id", nil); err == nil {
		t.Fatal("enable with file XDG_CONFIG_HOME should error")
	}

	// Atomic write failure in read-only autostart dir.
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	autoDir := filepath.Join(cfgHome, "autostart")
	if err := os.MkdirAll(autoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(autoDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(autoDir, 0o755) })
	if err := a.enable("id", nil); err == nil {
		t.Fatal("enable in read-only dir should error")
	}
	// Restore writable for subsequent findDesktopFile tests.
	if err := os.Chmod(autoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// findDesktopFile skips directories, non-desktop files and unreadable files.
	if err := os.Mkdir(filepath.Join(autoDir, "dir.desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(autoDir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(autoDir, "unreadable.desktop")
	if err := os.WriteFile(bad, []byte("Exec=/x\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(bad, 0o644) })
	if p, err := a.findDesktopFile(autoDir); err != nil || p != "" {
		t.Fatalf("findDesktopFile skip branches = %q, %v", p, err)
	}
	// Remove failure in read-only dir with a matching desktop file.
	exe, err := executablePath()
	if err != nil {
		t.Fatal(err)
	}
	match := filepath.Join(autoDir, "match.desktop")
	if err := os.WriteFile(match, []byte("[Desktop Entry]\nExec="+exe+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(autoDir, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := a.disable(); err == nil {
		t.Fatal("disable in read-only dir should error")
	}
	if err := os.Chmod(autoDir, 0o755); err != nil {
		t.Fatal(err)
	}
}

type finalFakeFileInfo struct{}

func (finalFakeFileInfo) Name() string       { return "x" }
func (finalFakeFileInfo) Size() int64        { return 0 }
func (finalFakeFileInfo) Mode() os.FileMode  { return 0o700 }
func (finalFakeFileInfo) ModTime() time.Time { return time.Time{} }
func (finalFakeFileInfo) IsDir() bool        { return true }
func (finalFakeFileInfo) Sys() any           { return nil }

type finalSliceListener struct {
	conns []net.Conn
	idx   int
	done  chan struct{}
}

func (l *finalSliceListener) Accept() (net.Conn, error) {
	if l.idx >= len(l.conns) {
		<-l.done
		return nil, errors.New("closed")
	}
	c := l.conns[l.idx]
	l.idx++
	return c, nil
}
func (l *finalSliceListener) Close() error   { return nil }
func (l *finalSliceListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestFinalInstanceUnixBranches(t *testing.T) {
	// privateFallbackDir returns private TMPDIR directly.
	priv := t.TempDir()
	if err := os.Chmod(priv, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", priv)
	if got := privateFallbackDir(); got != priv {
		t.Fatalf("privateFallbackDir = %q, want %q", got, priv)
	}
	if ownedByCurrentUser(finalFakeFileInfo{}) {
		t.Fatal("fake FileInfo must not be ownedByCurrentUser")
	}
	if peerTrusted(&fakeConn{}) {
		t.Fatal("non-UnixConn peer must not be trusted")
	}
	// Reset runtime dir to a temp dir for controlled lock tests.
	_ = runtimeDir()
	savedDir := runtimeDirPath
	t.Cleanup(func() { runtimeDirPath = savedDir })
	runtimeDirPath = t.TempDir()

	// OpenFile failure when runtimeDirPath is a file.
	file := filepath.Join(t.TempDir(), "notdir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	runtimeDirPath = file
	if _, err := acquireInstanceLock("lockerr", nil); err == nil {
		t.Fatal("acquireInstanceLock with file runtimeDir should fail")
	}
	// Listen failure when socket path is a non-empty directory.
	runtimeDirPath = t.TempDir()
	lockPath, sockPath := instanceFiles("listen-err")
	if filepath.Dir(lockPath) != runtimeDirPath {
		// instanceFiles may use cached runtimeDir; use returned dir.
		runtimeDirPath = filepath.Dir(lockPath)
	}
	if err := os.MkdirAll(sockPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sockPath, "keep"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := acquireInstanceLock("listen-err", nil); err == nil {
		t.Fatal("acquireInstanceLock with blocked socket path should fail")
	}
	_ = os.RemoveAll(sockPath)

	// serveInstanceSocket drops peers when not trusted, and handles bad payloads.
	done := make(chan struct{})
	defer close(done)
	c1, c2 := net.Pipe()
	ln := &finalSliceListener{conns: []net.Conn{c1}, done: done}
	go serveInstanceSocket(ln, nil)
	go func() { _, _ = c2.Write([]byte("x")); _ = c2.Close() }()
	// Wait for the handler goroutine to consume/close.
	_ = c2.SetReadDeadline(time.Now().Add(time.Second))
	_, _ = io.ReadAll(c2)

	// Real unix listener for invalid JSON branch and trusted peer path.
	sockDir := t.TempDir()
	realLn, err := net.Listen("unix", filepath.Join(sockDir, "s.sock"))
	if err != nil {
		t.Fatal(err)
	}
	go serveInstanceSocket(realLn, nil)
	conn, err := net.Dial("unix", realLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("not-json")); err != nil {
		t.Fatal(err)
	}
	if uc, ok := conn.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _ = io.ReadAll(conn)
	_ = conn.Close()
	_ = realLn.Close()

	// peerTrusted with a closed UnixConn exercises peerUID error propagation.
	ln2, err := net.Listen("unix", filepath.Join(sockDir, "p.sock"))
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan net.Conn, 1)
	go func() {
		c, _ := ln2.Accept()
		accepted <- c
	}()
	client, err := net.Dial("unix", ln2.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	srv := <-accepted
	_ = srv.Close()
	if peerTrusted(srv) {
		t.Fatal("closed UnixConn must not be trusted")
	}
	_ = client.Close()
	_ = ln2.Close()

	// sendInstanceMessage to a nonexistent socket returns an error.
	runtimeDirPath = t.TempDir()
	if err := sendInstanceMessage("no-such-listener", []string{"a"}); err == nil {
		t.Fatal("sendInstanceMessage without listener should fail")
	}
}

type fakeConn struct{}

func (*fakeConn) Read([]byte) (int, error)           { return 0, io.EOF }
func (*fakeConn) Write(p []byte) (int, error)        { return len(p), nil }
func (*fakeConn) Close() error                       { return nil }
func (*fakeConn) LocalAddr() net.Addr                { return &net.TCPAddr{} }
func (*fakeConn) RemoteAddr() net.Addr               { return &net.TCPAddr{} }
func (*fakeConn) SetDeadline(t time.Time) error      { return nil }
func (*fakeConn) SetReadDeadline(t time.Time) error  { return nil }
func (*fakeConn) SetWriteDeadline(t time.Time) error { return nil }

var _ = sync.WaitGroup{}
