//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"bytes"
	"runtime"
	"testing"
	"unsafe"
)

func TestPinResponsePinsAndReleases(t *testing.T) {
	data := []byte("webkit zero copy")
	ptr := pinResponse(data)
	if ptr == nil {
		t.Fatal("pinResponse(non-empty) returned nil")
	}
	check := func() {
		t.Helper()
		if got := unsafe.Slice((*byte)(ptr), len(data)); !bytes.Equal(got, data) {
			t.Fatalf("pinned bytes changed: %q", got)
		}
	}
	check()
	runtime.GC()
	check()

	key := uintptr(ptr)
	pinnedMu.Lock()
	_, ok := pinnedResp[key]
	pinnedMu.Unlock()
	if !ok {
		t.Fatal("pinned response missing from registry")
	}

	releasePinnedResponse(key)
	pinnedMu.Lock()
	_, still := pinnedResp[key]
	pinnedMu.Unlock()
	if still {
		t.Fatal("releasePinnedResponse left the registry entry behind")
	}

	if pinResponse(nil) != nil || pinResponse([]byte{}) != nil {
		t.Fatal("empty data must yield a nil pointer")
	}
}

func TestDrainPinnedResponses(t *testing.T) {
	ptr := pinResponse([]byte("pending stream"))
	if ptr == nil {
		t.Fatal("pinResponse returned nil")
	}
	drainPinnedResponses()
	pinnedMu.Lock()
	n := len(pinnedResp)
	pinnedMu.Unlock()
	if n != 0 {
		t.Fatalf("registry has %d entries after drain", n)
	}
	// Releasing a key after the drain must be a harmless no-op.
	releasePinnedResponse(uintptr(ptr))
}
