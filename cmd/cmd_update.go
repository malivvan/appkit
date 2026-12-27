//go:build !android

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

// UpdatePrivateKeyEnv is the environment variable that can supply the hex
// ed25519 private key seed instead of --key (useful in CI).
const UpdatePrivateKeyEnv = "APPKIT_UPDATE_PRIVATE_KEY"

// generateUpdateKeypair creates an ed25519 keypair and returns the hex-encoded
// seed (32 bytes / 64 hex chars) and public key (32 bytes / 64 hex chars).
func generateUpdateKeypair() (pubHex, privHex string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate ed25519 key: %w", err)
	}
	return hex.EncodeToString(pub), hex.EncodeToString(priv.Seed()), nil
}

// parseUpdatePrivateKey decodes a hex-encoded ed25519 private key. It accepts
// either a 32-byte seed (64 hex chars, from `appkit update keygen`) or a full
// 64-byte private key (128 hex chars).
func parseUpdatePrivateKey(hexKey string) (ed25519.PrivateKey, error) {
	hexKey = strings.TrimSpace(hexKey)
	if hexKey == "" {
		return nil, errors.New("empty ed25519 private key")
	}
	raw, err := hex.DecodeString(hexKey)
	if err != nil {
		return nil, fmt.Errorf("invalid ed25519 private key hex: %w", err)
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	default:
		return nil, fmt.Errorf("invalid ed25519 private key length %d (want %d-byte seed or %d-byte key)", len(raw), ed25519.SeedSize, ed25519.PrivateKeySize)
	}
}

// updatePublicKeyHex derives the hex-encoded public key from a private key.
func updatePublicKeyHex(priv ed25519.PrivateKey) string {
	return hex.EncodeToString(priv.Public().(ed25519.PublicKey))
}

// loadUpdatePrivateKey reads the private key from a file (--key) or, when the
// path is empty, from APPKIT_UPDATE_PRIVATE_KEY.
func loadUpdatePrivateKey(keyPath string) (ed25519.PrivateKey, error) {
	var hexKey string
	if strings.TrimSpace(keyPath) != "" {
		data, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, fmt.Errorf("read update key: %w", err)
		}
		hexKey = string(data)
	} else {
		hexKey = os.Getenv(UpdatePrivateKeyEnv)
		if strings.TrimSpace(hexKey) == "" {
			return nil, fmt.Errorf("no update private key: pass --key FILE or set %s", UpdatePrivateKeyEnv)
		}
	}
	return parseUpdatePrivateKey(hexKey)
}

// signUpdateFile signs the bytes of path with priv and writes the hex signature
// to sigPath (default path + ".sig"), returning sigPath.
func signUpdateFile(path string, priv ed25519.PrivateKey, sigPath string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	sig := ed25519.Sign(priv, data)
	if sigPath == "" {
		sigPath = path + ".sig"
	}
	line := hex.EncodeToString(sig) + "\n"
	if err := os.WriteFile(sigPath, []byte(line), 0o644); err != nil {
		return "", fmt.Errorf("write signature %s: %w", sigPath, err)
	}
	return sigPath, nil
}

// verifyUpdateSignature verifies the hex signature in sigHex for data using the
// hex public key pubHex.
func verifyUpdateSignature(data []byte, sigHex, pubHex string) error {
	pub, err := hex.DecodeString(strings.TrimSpace(pubHex))
	if err != nil {
		return fmt.Errorf("invalid public key hex: %w", err)
	}
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid public key length %d (want %d)", len(pub), ed25519.PublicKeySize)
	}
	sig, err := hex.DecodeString(strings.TrimSpace(sigHex))
	if err != nil {
		return fmt.Errorf("invalid signature hex: %w", err)
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), data, sig) {
		return errors.New("signature verification failed")
	}
	return nil
}

// verifyUpdateFile reads path and sigPath and verifies the signature.
func verifyUpdateFile(path, sigPath, pubHex string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	sigData, err := os.ReadFile(sigPath)
	if err != nil {
		return fmt.Errorf("read signature %s: %w", sigPath, err)
	}
	return verifyUpdateSignature(data, string(sigData), pubHex)
}

func newUpdateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Sign desktop releases and manage ed25519 update keys",
		Long: `Generate ed25519 keys and sign desktop release binaries for appkit's
auto-update support (github.com/malivvan/appkit/update).

The public key goes in appkit.yml (update.public_key); the private key seed is
stored in the GitHub repository secret APPKIT_UPDATE_PRIVATE_KEY and is used to
sign each released binary (writing <binary>.sig).`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("update: unknown subcommand %q (run `appkit update --help`)", args[0])
			}
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newUpdateKeygenCmd(),
		newUpdatePublicCmd(),
		newUpdateSignCmd(),
		newUpdateVerifyCmd(),
		newUpdateSignDirCmd(),
	)
	return cmd
}

func newUpdateKeygenCmd() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "keygen",
		Short: "Generate an ed25519 keypair (public key for appkit.yml, private key for CI)",
		Args:  cobra.NoArgs,
		Example: `  appkit update keygen --out update-key.hex
  # -> paste the printed public key into appkit.yml update.public_key
  # -> store update-key.hex in the GitHub secret APPKIT_UPDATE_PRIVATE_KEY`,
		RunE: func(*cobra.Command, []string) error {
			pubHex, privHex, err := generateUpdateKeypair()
			if err != nil {
				return err
			}
			Section("appkit update keygen")
			Success("public_key: " + Cyan(pubHex))
			if out == "" {
				Warning("private key (secret; export as " + UpdatePrivateKeyEnv + "): " + Yellow(privHex))
				Info("paste public_key into appkit.yml under update:, keep the private key secret")
				return nil
			}
			if err := os.WriteFile(out, []byte(privHex+"\n"), 0o600); err != nil {
				return fmt.Errorf("write private key %s: %w", out, err)
			}
			Success("wrote private key to " + Cyan(out))
			Info("store its contents in the GitHub secret " + Bold(UpdatePrivateKeyEnv))
			Info("paste public_key into appkit.yml under update:")
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "write the private key seed (hex) to this file (mode 0600)")
	return cmd
}

func newUpdatePublicCmd() *cobra.Command {
	var key string
	cmd := &cobra.Command{
		Use:   "public",
		Short: "Print the public key (hex) for an ed25519 private key",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			priv, err := loadUpdatePrivateKey(key)
			if err != nil {
				return err
			}
			Success("public_key: " + Cyan(updatePublicKeyHex(priv)))
			return nil
		},
	}
	cmd.Flags().StringVar(&key, "key", "", "private key file (default: env "+UpdatePrivateKeyEnv+")")
	return cmd
}

func newUpdateSignCmd() *cobra.Command {
	var file, key, out string
	cmd := &cobra.Command{
		Use:   "sign",
		Short: "Sign a release binary (writes <file>.sig by default)",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if strings.TrimSpace(file) == "" {
				return errors.New("update sign: --file BINARY is required")
			}
			priv, err := loadUpdatePrivateKey(key)
			if err != nil {
				return err
			}
			sigPath, err := signUpdateFile(file, priv, out)
			if err != nil {
				return err
			}
			Success("signed " + Cyan(file) + " -> " + Cyan(sigPath))
			return nil
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "binary to sign")
	cmd.Flags().StringVar(&key, "key", "", "private key file (default: env "+UpdatePrivateKeyEnv+")")
	cmd.Flags().StringVar(&out, "out", "", "signature output path (default: <file>.sig)")
	return cmd
}

func newUpdateVerifyCmd() *cobra.Command {
	var file, sig, public string
	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Verify a release binary against its .sig and public key",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if strings.TrimSpace(file) == "" || strings.TrimSpace(sig) == "" || strings.TrimSpace(public) == "" {
				return errors.New("update verify: --file, --sig and --public are required")
			}
			if err := verifyUpdateFile(file, sig, public); err != nil {
				return err
			}
			Success("verified " + Cyan(file))
			return nil
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "binary to verify")
	cmd.Flags().StringVar(&sig, "sig", "", "signature file")
	cmd.Flags().StringVar(&public, "public", "", "hex ed25519 public key")
	return cmd
}

func newUpdateSignDirCmd() *cobra.Command {
	var dir, key, match string
	cmd := &cobra.Command{
		Use:   "sign-dir",
		Short: "Sign every desktop release binary in a directory",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if strings.TrimSpace(dir) == "" {
				return errors.New("update sign-dir: --dir DIR is required")
			}
			priv, err := loadUpdatePrivateKey(key)
			if err != nil {
				return err
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				return fmt.Errorf("read %s: %w", dir, err)
			}
			var names []string
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".sig") ||
					strings.HasSuffix(name, ".sha256") || strings.HasSuffix(name, ".json") {
					continue
				}
				if match != "" && !strings.Contains(name, match) {
					continue
				}
				names = append(names, name)
			}
			sort.Strings(names)
			if len(names) == 0 {
				return fmt.Errorf("update sign-dir: no binaries found in %s", dir)
			}
			for _, name := range names {
				p := filepath.Join(dir, name)
				if _, err := signUpdateFile(p, priv, ""); err != nil {
					return err
				}
				Success("signed " + Cyan(p))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "directory containing release binaries")
	cmd.Flags().StringVar(&key, "key", "", "private key file (default: env "+UpdatePrivateKeyEnv+")")
	cmd.Flags().StringVar(&match, "match", "", "only sign files whose name contains this substring")
	return cmd
}
