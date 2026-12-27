//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"runtime"
	"sync"
	"unsafe"
)

// pinnedResponse owns a pinned Go byte slice that a WebKitGTK memory input
// stream references directly. releasePinnedResponse unpins it when GLib
// invokes the stream's destroy notify.
type pinnedResponse struct {
	pinner runtime.Pinner
	data   []byte
}

var (
	pinnedMu   sync.Mutex
	pinnedResp = map[uintptr]*pinnedResponse{}
)

// pinResponse pins data and returns a pointer to its first byte (nil for empty
// data). GLib hands that same pointer to the stream's destroy callback, which
// looks the entry up and unpins it. The returned pointer is valid until the
// callback runs (or for an empty slice, never referenced).
func pinResponse(data []byte) unsafe.Pointer {
	if len(data) == 0 {
		return nil
	}
	entry := &pinnedResponse{data: data}
	entry.pinner.Pin(&data[0])
	ptr := unsafe.Pointer(&data[0])
	key := uintptr(ptr)
	pinnedMu.Lock()
	pinnedResp[key] = entry
	pinnedMu.Unlock()
	return ptr
}

// releasePinnedResponse is the GDestroyNotify target for a pinned stream
// buffer: it removes the registry entry and unpins the Go slice.
func releasePinnedResponse(key uintptr) {
	pinnedMu.Lock()
	entry := pinnedResp[key]
	delete(pinnedResp, key)
	pinnedMu.Unlock()
	if entry != nil {
		entry.pinner.Unpin()
		entry.data = nil
	}
}

// drainPinnedResponses unpins and clears every entry still in the registry. It
// is called when the last webview engine is torn down, so a stream whose
// destroy notify never fired does not leak pinned memory. It must only run when
// no webview remains (pins are process-global and may still be referenced while
// any view is alive).
func drainPinnedResponses() {
	pinnedMu.Lock()
	entries := make([]*pinnedResponse, 0, len(pinnedResp))
	for k, e := range pinnedResp {
		entries = append(entries, e)
		delete(pinnedResp, k)
	}
	pinnedMu.Unlock()
	for _, e := range entries {
		e.pinner.Unpin()
		e.data = nil
	}
}
