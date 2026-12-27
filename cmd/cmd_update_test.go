//go:build !android

package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateKeypairSignVerify(t *testing.T) {
	pubHex, privHex, err := generateUpdateKeypair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	if len(pubHex) != 64 {
		t.Fatalf("public key hex len = %d, want 64", len(pubHex))
	}
	if len(privHex) != 64 {
		t.Fatalf("private seed hex len = %d, want 64", len(privHex))
	}
	priv, err := parseUpdatePrivateKey(privHex)
	if err != nil {
		t.Fatalf("parse private key: %v", err)
	}
	if got := updatePublicKeyHex(priv); got != pubHex {
		t.Fatalf("derived public = %s, want %s", got, pubHex)
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "myapp_linux_amd64")
	if err := os.WriteFile(bin, []byte("release binary bytes"), 0o755); err != nil {
		t.Fatal(err)
	}
	sigPath, err := signUpdateFile(bin, priv, "")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if sigPath != bin+".sig" {
		t.Fatalf("sig path = %q, want %q", sigPath, bin+".sig")
	}
	if err := verifyUpdateFile(bin, sigPath, pubHex); err != nil {
		t.Fatalf("verify: %v", err)
	}

	// Tampering must fail verification.
	if err := os.WriteFile(bin, []byte("tampered binary bytes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyUpdateFile(bin, sigPath, pubHex); err == nil {
		t.Fatal("expected verification failure for tampered binary")
	}
}

func TestUpdatePrivateKeyFormats(t *testing.T) {
	pubHex, privHex, err := generateUpdateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	seedOnly, err := parseUpdatePrivateKey(privHex)
	if err != nil {
		t.Fatal(err)
	}
	fullHex := hex.EncodeToString(seedOnly)
	full, err := parseUpdatePrivateKey(fullHex)
	if err != nil {
		t.Fatalf("parse full private key: %v", err)
	}
	if got := updatePublicKeyHex(full); got != pubHex {
		t.Fatalf("derived public = %s, want %s", got, pubHex)
	}
	if _, err := parseUpdatePrivateKey("not-hex"); err == nil {
		t.Fatal("expected error for non-hex key")
	}
	if _, err := parseUpdatePrivateKey("abcd"); err == nil {
		t.Fatal("expected error for short key")
	}
}

func TestUpdatePublicFromEnv(t *testing.T) {
	pubHex, privHex, err := generateUpdateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(UpdatePrivateKeyEnv, privHex)
	priv, err := loadUpdatePrivateKey("")
	if err != nil {
		t.Fatalf("load from env: %v", err)
	}
	if got := updatePublicKeyHex(priv); got != pubHex {
		t.Fatalf("derived public = %s, want %s", got, pubHex)
	}
}

func TestUpdateVerifySignatureDirect(t *testing.T) {
	pubHex, privHex, err := generateUpdateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	priv, _ := parseUpdatePrivateKey(privHex)
	data := []byte("hello")
	sig := hex.EncodeToString(ed25519.Sign(priv, data))
	if err := verifyUpdateSignature(data, sig, pubHex); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := verifyUpdateSignature(data, sig, strings.Repeat("00", 32)); err == nil {
		t.Fatal("expected failure with wrong public key")
	}
	if err := verifyUpdateSignature([]byte("bye"), sig, pubHex); err == nil {
		t.Fatal("expected failure for modified data")
	}
}
