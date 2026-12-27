//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstanceFingerprintIs128Bit(t *testing.T) {
	if got := len(instanceFingerprint("demo")); got != 32 {
		t.Fatalf("instanceFingerprint length = %d, want 32 hex chars (128-bit)", got)
	}
	if instanceFingerprint("a") == instanceFingerprint("b") {
		t.Fatal("distinct ids must fingerprint differently")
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
