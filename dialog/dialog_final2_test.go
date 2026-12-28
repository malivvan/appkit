//go:build (linux || freebsd || netbsd) && !android

package dialog

import (
	"testing"
	"unsafe"

	"github.com/malivvan/purego"
)

func TestFinalDialogBranches(t *testing.T) {
	if err := ensureInit(); err != nil {
		t.Skipf("GTK unavailable: %v", err)
	}
	// addFilters auto-generated name loop.
	finalStub(t, &gtkFileFilterNew, func() uintptr { return 1 })
	finalStub(t, &gtkFileFilterSetName, func(filter uintptr, name string) {})
	finalStub(t, &gtkFileFilterAddPattern, func(filter uintptr, pattern string) {})
	finalStub(t, &gtkFileChooserAddFilter, func(chooser, filter uintptr) {})
	addFilters(1, []FileFilter{{Extensions: []string{"txt", ".log"}}})

	// gtkReadyCheck false path.
	finalStub(t, &gtkReadyCheck, func() bool { return false })
	if paths, err := Open(Options{Type: TypeOpen}); err != nil || paths != nil {
		t.Fatalf("Open not ready = %v, %v", paths, err)
	}
	finalStub(t, &gtkReadyCheck, func() bool { return true })

	// responseCallback body via purego callback invocation.
	if responseCallback != 0 {
		token := uintptr(777)
		st := &responseState{}
		responseMu.Lock()
		responseStates[token] = st
		responseMu.Unlock()
		var cb func(uintptr, uintptr, uintptr) uintptr
		purego.RegisterFunc(&cb, responseCallback)
		resp := int32(gtkResponseAccept)
		if got := cb(0, uintptr(uint32(resp)), token); got != 0 {
			t.Fatalf("response callback return = %d", got)
		}
		responseMu.Lock()
		done, response := st.done, st.response
		delete(responseStates, token)
		responseMu.Unlock()
		if !done || response != gtkResponseAccept {
			t.Fatalf("response state = %v %d", done, response)
		}
		// Unknown token branch.
		cb(0, 0, 9999)
	}

	// showNativeDialog loop iteration line: show doesn't complete; iteration does.
	finalStub(t, &gtk4, false)
	finalStub(t, &gSignalConnectData, func(instance uintptr, signal string, handler, data, destroy, flags uintptr) uint64 {
		token := data
		finalStub(t, &gMainContextIteration, func(ctx uintptr, mayBlock bool) bool {
			responseMu.Lock()
			if st := responseStates[token]; st != nil {
				st.response = gtkResponseAccept
				st.done = true
			}
			responseMu.Unlock()
			return false
		})
		return 1
	})
	finalStub(t, &gtkNativeDialogSetModal, func(dialog uintptr, modal bool) {})
	finalStub(t, &gtkNativeDialogShow, func(dialog uintptr) {})
	finalStub(t, &gtkNativeDialogHide, func(dialog uintptr) {})
	finalStub(t, &gObjectUnref, func(obj uintptr) {})
	finalStub(t, &gFree, func(p uintptr) {})
	finalStub(t, &gtkFileChooserNativeNew, func(title string, parent uintptr, action int, accept, cancel string) uintptr { return 1 })
	finalStub(t, &gtkFileChooserSetSelectMultiple, func(chooser uintptr, multiple bool) {})
	finalStub(t, &gtkFileChooserGetFilename, func(chooser uintptr) uintptr { return 0 })
	// Empty filename pointer branch.
	empty := append([]byte(""), 0) //nolint:gocritic // single zero byte
	finalStub(t, &gtkFileChooserGetFilename, func(chooser uintptr) uintptr { return uintptr(unsafe.Pointer(&empty[0])) })
	if paths, err := Open(Options{Type: TypeOpen}); err != nil || paths != nil {
		t.Fatalf("Open empty selection = %v, %v", paths, err)
	}
	// gtk4 filePathOf empty path branch.
	finalStub(t, &gtk4, true)
	finalStub(t, &gtkFileChooserGetFile, func(chooser uintptr) uintptr { return 5 })
	finalStub(t, &gFileGetPath, func(file uintptr) uintptr { return 0 })
	if paths, err := Open(Options{Type: TypeOpen}); err != nil || paths != nil {
		t.Fatalf("Open gtk4 empty path = %v, %v", paths, err)
	}
}
