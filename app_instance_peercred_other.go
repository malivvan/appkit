//go:build unix && !android && !linux && !darwin && !freebsd

package appkit

import "net"

// peerUID is unavailable here; peerTrusted falls back to the private runtime
// directory's permissions.
func peerUID(*net.UnixConn) (uint32, error) { return 0, errPeerCredUnsupported }
