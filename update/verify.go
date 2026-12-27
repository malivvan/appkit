package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// DecodePublicKey decodes a hex-encoded ed25519 public key (64 hex chars).
func DecodePublicKey(hexKey string) ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(hexKey))
	if err != nil {
		return nil, fmt.Errorf("update: invalid public key hex: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("update: invalid public key length %d (want %d)", len(raw), ed25519.PublicKeySize)
	}
	return raw, nil
}

// DecodeSignature decodes a hex-encoded ed25519 signature (128 hex chars).
func DecodeSignature(s string) ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("update: invalid signature hex: %w", err)
	}
	if len(raw) != ed25519.SignatureSize {
		return nil, fmt.Errorf("update: invalid signature length %d (want %d)", len(raw), ed25519.SignatureSize)
	}
	return raw, nil
}

// VerifyBytes verifies that sig is a valid ed25519 signature of data under pub.
func VerifyBytes(pub, data, sig []byte) error {
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("update: invalid public key length %d", len(pub))
	}
	if len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("update: invalid signature length %d", len(sig))
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), data, sig) {
		return errors.New("update: signature verification failed")
	}
	return nil
}

// SHA256Hex returns the lowercase hex SHA-256 of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
