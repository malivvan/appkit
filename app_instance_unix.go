//go:build unix && !android

package appkit

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
)

const (
	// maxInstanceMsg bounds the forwarded-argument payload a peer may send, so
	// a local attacker cannot exhaust memory with an unbounded stream.
	maxInstanceMsg = 64 << 10
	// maxInstanceConns bounds concurrent single-instance connections.
	maxInstanceConns = 16
)

var (
	runtimeDirOnce sync.Once
	runtimeDirPath string
)

// runtimeDir is where the single-instance lock/socket live: XDG_RUNTIME_DIR when
// it exists and is writable, otherwise the system temp dir.
func runtimeDir() string {
	runtimeDirOnce.Do(func() {
		runtimeDirPath = privateFallbackDir()
		if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" && isDirWritable(d) {
			runtimeDirPath = d
		}
	})
	return runtimeDirPath
}

// privateFallbackDir returns a per-user 0700 directory under the system temp
// dir when XDG_RUNTIME_DIR is unavailable, so the single-instance socket is not
// exposed in a world-writable location. When the system temp dir is already a
// private, user-owned directory (e.g. macOS's per-user TMPDIR) it is used
// directly so unix socket paths stay short.
func privateFallbackDir() string {
	tmp := os.TempDir()
	if info, err := os.Stat(tmp); err == nil && info.IsDir() &&
		info.Mode().Perm()&0o077 == 0 && ownedByCurrentUser(info) {
		return tmp
	}
	dir := filepath.Join(tmp, "appkit-"+strconv.Itoa(os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err == nil {
		_ = os.Chmod(dir, 0o700)
		return dir
	}
	return tmp
}

func ownedByCurrentUser(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return st.Uid == uint32(os.Getuid())
}

func isDirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".appkit-write-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func instanceFiles(id string) (lock, sock string) {
	stem := filepath.Join(runtimeDir(), "native-si-"+instanceFingerprint(id))
	return stem + ".lock", stem + ".sock"
}

// acquireInstanceLock takes the single-instance lock for id: an exclusive flock
// on a lock file (so a second process fails with errInstanceRunning) plus a Unix
// socket the running instance uses to receive forwarded arguments.
func acquireInstanceLock(id string, onMessage func([]string)) (*instanceGuard, error) {
	lockPath, sockPath := instanceFiles(id)
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	fd := int(f.Fd())
	err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errInstanceRunning
		}
		return nil, err
	}

	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		_ = f.Close()
		return nil, err
	}
	// The socket must not be group/world accessible even if the directory is.
	// Tighten it immediately after bind; runtimeDir() guarantees a per-user
	// 0700 directory (or XDG_RUNTIME_DIR), which closes the tiny pre-chmod
	// window for any other local user.
	_ = os.Chmod(sockPath, 0o600)
	go serveInstanceSocket(ln, onMessage)

	return &instanceGuard{release: func() error {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		err := f.Close()
		_ = os.Remove(lockPath)
		return err
	}}, nil
}

func serveInstanceSocket(ln net.Listener, onMessage func([]string)) {
	sem := make(chan struct{}, maxInstanceConns)
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case sem <- struct{}{}:
		default:
			// Too many concurrent peers; drop the excess.
			_ = conn.Close()
			continue
		}
		go func() {
			defer func() { <-sem; _ = conn.Close() }()
			if !peerTrusted(conn) {
				return
			}
			data, err := io.ReadAll(io.LimitReader(conn, maxInstanceMsg+1))
			if err != nil || len(data) > maxInstanceMsg {
				return
			}
			var args []string
			if json.Unmarshal(data, &args) != nil || onMessage == nil {
				return
			}
			// A panic in the user's App.Exec must not take down the process.
			defer func() {
				if r := recover(); r != nil {
					log.Printf("appkit: single-instance Exec panicked: %v", r)
				}
			}()
			onMessage(args)
		}()
	}
}

// errPeerCredUnsupported is returned by peerUID on platforms with no peer
// credential API; the caller then relies on the private runtime directory.
var errPeerCredUnsupported = errors.New("peer credentials unsupported")

// peerTrusted reports whether conn comes from the same effective UID. A peer
// we cannot verify is rejected.
//
// On platforms without a peer-credential API, peerUID returns
// errPeerCredUnsupported and this falls back to trusting the connection. That
// fallback is only sound because runtimeDir() is a per-user 0700 directory
// (XDG_RUNTIME_DIR or privateFallbackDir) that no other local user can access.
func peerTrusted(conn net.Conn) bool {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	uid, err := peerUID(uc)
	if errors.Is(err, errPeerCredUnsupported) {
		return true
	}
	if err != nil {
		return false
	}
	return uid == uint32(os.Getuid())
}

func sendInstanceMessage(id string, args []string) error {
	_, sockPath := instanceFiles(id)
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	_, err = conn.Write(data)
	return err
}
