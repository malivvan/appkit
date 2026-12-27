package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"testing"
)

func TestVerifyBytes(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("release binary")
	sig := ed25519.Sign(priv, data)
	if err := VerifyBytes(pub, data, sig); err != nil {
		t.Fatalf("verify valid: %v", err)
	}
	if err := VerifyBytes(pub, []byte("tampered"), sig); err == nil {
		t.Fatal("expected failure for tampered data")
	}
	pub2, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := VerifyBytes(pub2, data, sig); err == nil {
		t.Fatal("expected failure for wrong key")
	}
	if err := VerifyBytes(nil, data, sig); err == nil {
		t.Fatal("expected failure for empty key")
	}
}

func TestDecodeHelpers(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	gotPub, err := DecodePublicKey(hex.EncodeToString(pub))
	if err != nil {
		t.Fatalf("DecodePublicKey: %v", err)
	}
	if string(gotPub) != string(pub) {
		t.Fatal("decoded public key mismatch")
	}
	if _, err := DecodePublicKey("zz"); err == nil {
		t.Fatal("expected error for non-hex public key")
	}
	if _, err := DecodePublicKey("abcd"); err == nil {
		t.Fatal("expected error for short public key")
	}

	sig := ed25519.Sign(priv, []byte("x"))
	gotSig, err := DecodeSignature(hex.EncodeToString(sig) + "\n")
	if err != nil {
		t.Fatalf("DecodeSignature: %v", err)
	}
	if string(gotSig) != string(sig) {
		t.Fatal("decoded signature mismatch")
	}
	if _, err := DecodeSignature("00"); err == nil {
		t.Fatal("expected error for short signature")
	}

	if got := SHA256Hex([]byte("abc")); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("SHA256Hex(abc) = %s", got)
	}
}
