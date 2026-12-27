//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"encoding/base64"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstanceFingerprintIs128Bit(t *testing.T) {
	fp := instanceFingerprint("demo")
	if len(fp) != 22 {
		t.Fatalf("instanceFingerprint length = %d, want 22 base64url chars (128-bit)", len(fp))
	}
	raw, err := base64.RawURLEncoding.DecodeString(fp)
	if err != nil || len(raw) != 16 {
		t.Fatalf("instanceFingerprint does not decode to 16 bytes: err=%v len=%d", err, len(raw))
	}
	if instanceFingerprint("a") == instanceFingerprint("b") {
		t.Fatal("distinct ids must fingerprint differently")
	}
}

func TestInstanceSocketPathFitsSunPath(t *testing.T) {
	_, sock := instanceFiles("demo")
	// sockaddr_un.sun_path is 104 bytes including NUL on macOS/BSD; the socket
	// path must stay under 103 bytes or bind fails with EINVAL.
	if len(sock) > 103 {
		t.Fatalf("instance socket path too long for unix sun_path (%d > 103): %s", len(sock), sock)
	}
}

func TestPeerTrustedSameUser(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "peer.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	defer func() { _ = ln.Close() }()
	trusted := make(chan bool, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			trusted <- false
			return
		}
		defer func() { _ = c.Close() }()
		trusted <- peerTrusted(c)
	}()
	cl, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cl.Close() }()
	if !<-trusted {
		t.Fatal("a same-UID unix peer must be trusted")
	}
}

func TestInstanceSocketDropsOversizedMessage(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "inst.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	defer func() { _ = ln.Close() }()
	got := make(chan []string, 1)
	go serveInstanceSocket(ln, func(args []string) { got <- args })

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	big := `["` + strings.Repeat("a", maxInstanceMsg+16) + `"]`
	_, _ = conn.Write([]byte(big))
	_ = conn.Close()
	select {
	case args := <-got:
		t.Fatalf("oversized message should be dropped, got %v", args)
	case <-time.After(300 * time.Millisecond):
	}

	conn2, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn2.Write([]byte(`["ok"]`))
	_ = conn2.Close()
	select {
	case args := <-got:
		if len(args) != 1 || args[0] != "ok" {
			t.Fatalf("args = %v, want [ok]", args)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("valid message was not delivered")
	}
}

func TestInstanceSocketRecoversExecPanic(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "inst-panic.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	defer func() { _ = ln.Close() }()
	got := make(chan []string, 1)
	go serveInstanceSocket(ln, func(args []string) {
		got <- args
		panic("exec boom")
	})

	send := func(msg string) {
		conn, err := net.Dial("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write([]byte(msg))
		_ = conn.Close()
	}
	send(`["first"]`)
	select {
	case args := <-got:
		if len(args) != 1 || args[0] != "first" {
			t.Fatalf("args = %v, want [first]", args)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first message was not delivered")
	}
	// The server must keep serving after the panicking Exec.
	send(`["second"]`)
	select {
	case args := <-got:
		if len(args) != 1 || args[0] != "second" {
			t.Fatalf("args = %v, want [second]", args)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server stopped serving after a panicking Exec")
	}
}
