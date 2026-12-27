package appkit

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"sync"
)

var errInstanceRunning = errors.New("appkit: another instance is already running")

var (
	primaryMu           sync.Mutex
	primaryInstanceHeld bool
)

// instanceGuard holds the process-wide single-instance lock. Release is
// idempotent, so it can be deferred alongside other cleanup.
type instanceGuard struct {
	once    sync.Once
	relErr  error
	release func() error
}

func (l *instanceGuard) Release() error {
	l.once.Do(func() { l.relErr = l.release() })
	return l.relErr
}

// instanceFingerprint returns a 128-bit hash of id, compactly encoded in
// base64url (22 chars, no padding) so the lock/socket file names stay within
// the unix sun_path length limit even under a long macOS temp dir.
func instanceFingerprint(id string) string {
	sum := sha256.Sum256([]byte(id))
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

func acquireGuard(id string, onMessage func([]string)) (*instanceGuard, error) {
	return acquireInstanceLock(id, onMessage)
}

func signalPeerInstance(id string, args []string) error { return sendInstanceMessage(id, args) }

// claimPrimaryInstance enforces single-instance mode when App.Exec is set: a
// first launch takes the lock and returns its release func, while a later launch
// forwards its arguments to the running instance and exits. Passing
// --new-instance skips the check entirely.
func claimPrimaryInstance(opts *appSetup) (func(), error) {
	if opts.Exec == nil || wantsNewInstance(os.Args) {
		return func() {}, nil
	}
	id := opts.ID
	if id == "" {
		return nil, errors.New("appkit: App.ID is required when App.Exec enables single-instance mode")
	}
	if isPrimaryInstance() {
		return func() {}, nil
	}
	inst, err := acquireGuard(id, opts.Exec)
	if errors.Is(err, errInstanceRunning) {
		_ = signalPeerInstance(id, os.Args[1:])
		os.Exit(0)
	}
	if err != nil {
		return nil, err
	}
	markPrimaryInstance(true)
	return func() {
		markPrimaryInstance(false)
		_ = inst.Release()
	}, nil
}

func wantsNewInstance(args []string) bool {
	for _, a := range args {
		if a == "--new-instance" {
			return true
		}
	}
	return false
}

func isPrimaryInstance() bool {
	primaryMu.Lock()
	defer primaryMu.Unlock()
	return primaryInstanceHeld
}

func markPrimaryInstance(v bool) {
	primaryMu.Lock()
	primaryInstanceHeld = v
	primaryMu.Unlock()
}
