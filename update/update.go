// Package update implements appkit's self-contained auto-updater: GitHub
// Releases discovery, semver comparison, ed25519 signature verification and
// atomic binary replacement with rollback.
//
// The transport (GitHub HTTPS) lives here in its own Go module so the appkit
// library module stays free of net/http and crypto/tls (see `make check-imports`).
//
// A typical flow:
//
//	m := update.New(update.Options{
//	    PublicKey: pubKey, // decoded from appkit.yml update.public_key
//	    Repo:      "owner/repo",
//	    Current:   version, // e.g. injected via -ldflags -X main.version
//	    Name:      "myapp",
//	})
//	rel, err := m.Check(ctx)
//	if err != nil || rel == nil {
//	    // up to date (or no newer matching release)
//	}
//	err = m.ApplyAndRestart(ctx, rel)
package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Options configures an updater.
type Options struct {
	PublicKey    []byte  // ed25519 public key (from appkit.yml update.public_key)
	Repo         string  // "owner/repo" for GitHub Releases
	Current      string  // current semver (e.g. "1.2.3"); empty treats it as 0.0.0
	InstallPath  string  // binary to replace; default: the running executable
	Name         string  // asset name prefix; default: executable base name
	Channel      string  // "stable" (default) or "beta" (include prereleases)
	AssetPattern string  // optional pattern with {name} {goos} {goarch} {version}
	Source       *Source // optional GitHub transport config
}

// Release describes one newer release matching the local platform.
type Release struct {
	Version      string // semver string, e.g. "1.2.3"
	Tag          string // GitHub tag, e.g. "v1.2.3"
	AssetName    string
	AssetURL     string
	SignatureURL string
}

// Manager checks for and applies updates for one Options configuration.
type Manager struct {
	Options
	src *Source
}

// New returns a Manager for o.
func New(o Options) *Manager {
	src := o.Source
	if src == nil {
		src = &Source{}
	}
	return &Manager{Options: o, src: src}
}

func (m *Manager) installPath() string {
	return installPathOf(m.Options)
}

func installPathOf(o Options) string {
	if strings.TrimSpace(o.InstallPath) != "" {
		return o.InstallPath
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved
	}
	return exe
}

// assetName builds the expected release asset name for version.
func assetName(o Options, version string) string {
	name := strings.TrimSpace(o.Name)
	if name == "" {
		if exe, err := os.Executable(); err == nil {
			name = filepath.Base(exe)
			name = strings.TrimSuffix(name, ".exe")
			name = strings.TrimSuffix(name, ".EXE")
		}
	}
	pattern := strings.TrimSpace(o.AssetPattern)
	if pattern == "" {
		pattern = "{name}_{goos}_{goarch}"
		if runtime.GOOS == "windows" {
			pattern += ".exe"
		}
	}
	return strings.NewReplacer(
		"{name}", name,
		"{goos}", runtime.GOOS,
		"{goarch}", runtime.GOARCH,
		"{version}", version,
	).Replace(pattern)
}

// Check returns the newest release newer than Options.Current that carries
// assets for this platform, or nil when the app is up to date.
func (m *Manager) Check(ctx context.Context) (*Release, error) {
	if strings.TrimSpace(m.Repo) == "" {
		return nil, errors.New("update: Options.Repo is required")
	}
	curStr := strings.TrimSpace(m.Current)
	if curStr == "" {
		curStr = "0.0.0"
	}
	cur, err := ParseSemVer(curStr)
	if err != nil {
		return nil, err
	}
	rels, err := m.src.fetchReleases(ctx, m.Repo)
	if err != nil {
		return nil, err
	}
	includePre := strings.EqualFold(m.Channel, "beta")
	var best *Release
	var bestVer SemVer
	for _, rel := range rels {
		if rel.Draft {
			continue
		}
		if rel.Prerelease && !includePre {
			continue
		}
		ver, err := ParseSemVer(rel.TagName)
		if err != nil {
			continue
		}
		if Compare(ver, cur) <= 0 {
			continue
		}
		want := assetName(m.Options, ver.String())
		candidates := []string{want}
		if strings.Contains(m.Options.AssetPattern, "{version}") {
			if tag := strings.TrimSpace(rel.TagName); tag != "" && tag != ver.String() {
				if alt := assetName(m.Options, tag); alt != want {
					candidates = append(candidates, alt)
				}
			}
		}
		var bin, sig *githubAsset
		for _, cand := range candidates {
			var b, s *githubAsset
			for i := range rel.Assets {
				a := &rel.Assets[i]
				if a.Name == cand {
					b = a
				}
				if a.Name == cand+".sig" {
					s = a
				}
			}
			if b != nil && s != nil {
				bin, sig = b, s
				break
			}
		}
		if bin == nil || sig == nil {
			continue
		}
		if best == nil || Compare(ver, bestVer) > 0 {
			bestVer = ver
			best = &Release{
				Version:      ver.String(),
				Tag:          rel.TagName,
				AssetName:    bin.Name,
				AssetURL:     bin.BrowserDownloadURL,
				SignatureURL: sig.BrowserDownloadURL,
			}
		}
	}
	return best, nil
}

// Download fetches the binary and its hex-decoded ed25519 signature for rel.
func (m *Manager) Download(ctx context.Context, rel *Release) (binary, sig []byte, err error) {
	if rel == nil {
		return nil, nil, errors.New("update: nil release")
	}
	if rel.AssetURL == "" {
		return nil, nil, errors.New("update: release has no asset url")
	}
	if rel.SignatureURL == "" {
		return nil, nil, errors.New("update: release has no signature asset")
	}
	binary, err = m.src.download(ctx, rel.AssetURL, maxAssetBytes)
	if err != nil {
		return nil, nil, err
	}
	sigText, err := m.src.download(ctx, rel.SignatureURL, 1<<20)
	if err != nil {
		return nil, nil, err
	}
	sig, err = DecodeSignature(string(sigText))
	if err != nil {
		return nil, nil, err
	}
	return binary, sig, nil
}

// Verify checks the ed25519 signature of binary under Options.PublicKey.
func (m *Manager) Verify(binary, sig []byte) error {
	return VerifyBytes(m.PublicKey, binary, sig)
}

// Apply downloads, verifies and atomically replaces the install path for rel.
// The binary is streamed to a temp file in the install directory (so a large
// asset is not buffered in memory during download); it is read once for the
// ed25519 verification and then renamed into place.
func (m *Manager) Apply(ctx context.Context, rel *Release) error {
	if rel == nil {
		return errors.New("update: nil release")
	}
	if rel.AssetURL == "" {
		return errors.New("update: release has no asset url")
	}
	if rel.SignatureURL == "" {
		return errors.New("update: release has no signature asset")
	}
	install := m.installPath()
	if install == "" {
		return errors.New("update: cannot resolve install path")
	}
	tmpPath, err := m.src.downloadTo(ctx, rel.AssetURL, maxAssetBytes, filepath.Dir(install))
	if err != nil {
		return err
	}
	binary, err := os.ReadFile(tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("update: read downloaded binary: %w", err)
	}
	sigText, err := m.src.download(ctx, rel.SignatureURL, 1<<20)
	if err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	sig, err := DecodeSignature(string(sigText))
	if err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := m.Verify(binary, sig); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	binary = nil // release the in-memory copy before renaming
	if err := replaceFile(install, tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// ApplyAndRestart applies the update and launches the new binary with the same
// arguments. The caller should exit the current process afterwards.
func (m *Manager) ApplyAndRestart(ctx context.Context, rel *Release) error {
	if err := m.Apply(ctx, rel); err != nil {
		return err
	}
	return restartBinary(m.installPath())
}

// Rollback restores the previous binary from the .old backup.
func (m *Manager) Rollback() error {
	return rollbackBinary(m.installPath())
}

// Check is the package-level convenience for New(o).Check(ctx).
func Check(ctx context.Context, o Options) (*Release, error) { return New(o).Check(ctx) }

// Verify checks that sig is a valid ed25519 signature of binary under
// o.PublicKey.
func Verify(o Options, binary, sig []byte) error { return VerifyBytes(o.PublicKey, binary, sig) }

// Apply atomically replaces the install path with an already-verified binary.
func Apply(o Options, binary []byte) error {
	return replaceBinary(installPathOf(o), binary)
}

// Rollback restores the previous binary from the .old backup.
func Rollback(o Options) error {
	return rollbackBinary(installPathOf(o))
}

// restartBinary starts install with the current process's arguments.
func restartBinary(install string) error {
	if install == "" {
		return errors.New("update: cannot restart: unknown executable path")
	}
	cmd := exec.Command(install, os.Args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("update: restart: %w", err)
	}
	return nil
}
