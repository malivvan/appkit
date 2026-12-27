//go:build (linux || freebsd || netbsd) && !android

package dialog

import (
	"runtime"
	"testing"
	"unsafe"
)

func stubVar[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func TestDialogOpenAndSelectionWithStubbedGTK(t *testing.T) {
	var cstrs [][]byte
	cptr := func(s string) uintptr {
		b := append([]byte(s), 0)
		cstrs = append(cstrs, b)
		return uintptr(unsafe.Pointer(&b[0]))
	}

	var lastAction int
	var lastMulti bool
	filterCount := 0
	stubVar(t, &gtkReadyCheck, func() bool { return true })
	stubVar(t, &gSignalConnectData, func(instance uintptr, signal string, handler, data, destroy, flags uintptr) uint64 { return 1 })
	stubVar(t, &gtkNativeDialogSetModal, func(dialog uintptr, modal bool) {})
	stubVar(t, &gtkNativeDialogHide, func(dialog uintptr) {})
	stubVar(t, &gObjectUnref, func(obj uintptr) {})
	stubVar(t, &gFree, func(p uintptr) {})
	stubVar(t, &gtkFileChooserSetSelectMultiple, func(chooser uintptr, multiple bool) { lastMulti = multiple })
	stubVar(t, &gtkFileChooserSetCurrentName, func(chooser uintptr, name string) {})
	stubVar(t, &gtkFileFilterNew, func() uintptr { return 2 })
	stubVar(t, &gtkFileFilterSetName, func(filter uintptr, name string) {})
	stubVar(t, &gtkFileFilterAddPattern, func(filter uintptr, pattern string) {})
	stubVar(t, &gtkFileChooserAddFilter, func(chooser, filter uintptr) { filterCount++ })
	stubVar(t, &gtkNativeDialogShow, func(dialog uintptr) {
		responseMu.Lock()
		for _, st := range responseStates {
			st.response = gtkResponseAccept
			st.done = true
		}
		responseMu.Unlock()
	})

	// GTK3 return paths.
	stubVar(t, &gtk4, false)
	stubVar(t, &gtkFileChooserNativeNew, func(title string, parent uintptr, action int, accept, cancel string) uintptr {
		lastAction = action
		return 1
	})
	stubVar(t, &gtkFileChooserSetCurrentFolder, func(chooser uintptr, path string) bool { return true })
	filePath := cptr("/tmp/one.txt")
	stubVar(t, &gtkFileChooserGetFilename, func(chooser uintptr) uintptr { return filePath })
	first := cptr("/tmp/a.txt")
	second := cptr("/tmp/b.txt")
	type slNode struct{ data, next uintptr }
	n2 := &slNode{data: second}
	n1 := &slNode{data: first, next: uintptr(unsafe.Pointer(n2))}
	stubVar(t, &gtkFileChooserGetFilenames, func(chooser uintptr) uintptr { return uintptr(unsafe.Pointer(n1)) })
	stubVar(t, &gSListFree, func(list uintptr) {})

	paths, err := Open(Options{Type: TypeOpen, Title: "Open", Directory: "/tmp", Extensions: []string{".txt"}, Filters: []FileFilter{{Name: "Text", Extensions: []string{"txt"}}}})
	if err != nil || len(paths) != 1 || paths[0] != "/tmp/one.txt" {
		t.Fatalf("Open gtk3 = %v, %v", paths, err)
	}
	if lastAction != gtkFileChooserActionOpen {
		t.Fatalf("action = %d", lastAction)
	}
	paths, err = Open(Options{Type: TypeOpenMultiple, Filters: []FileFilter{{Name: "Text", Extensions: []string{"txt"}}}})
	if err != nil || len(paths) != 2 || paths[0] != "/tmp/a.txt" || paths[1] != "/tmp/b.txt" {
		t.Fatalf("OpenMultiple gtk3 = %v, %v", paths, err)
	}
	if !lastMulti || filterCount == 0 {
		t.Fatal("expected multi-selection and filter setup")
	}
	// No filters but extensions triggers addExtensionFilter.
	paths, err = Open(Options{Type: TypeSave, Filename: "out.txt", Extensions: []string{"txt"}})
	if err != nil || lastAction != gtkFileChooserActionSave || len(paths) != 1 {
		t.Fatalf("Save gtk3 = %v, %v (action %d)", paths, err, lastAction)
	}
	paths, err = Open(Options{Type: TypeDirectory})
	if err != nil || lastAction != gtkFileChooserActionSelectFolder || len(paths) != 1 {
		t.Fatalf("Directory gtk3 = %v, %v", paths, err)
	}

	// GTK4 return paths.
	stubVar(t, &gtk4, true)
	stubVar(t, &gFileNewForPath, func(path string) uintptr { return 3 })
	stubVar(t, &gtkFileChooserSetCurrentFolder4, func(chooser, file, err uintptr) bool { return true })
	fileID := uintptr(5)
	stubVar(t, &gtkFileChooserGetFile, func(chooser uintptr) uintptr { return fileID })
	stubVar(t, &gtkFileChooserGetFiles, func(chooser uintptr) uintptr { return 9 })
	stubVar(t, &gFileGetPath, func(file uintptr) uintptr {
		if file == 0 {
			return 0
		}
		return cptr("/tmp/gtk4.txt")
	})
	stubVar(t, &gListModelGetNItems, func(model uintptr) uint32 { return 2 })
	stubVar(t, &gListModelGetItem, func(model uintptr, pos uint32) uintptr {
		if pos == 0 {
			return 0
		}
		return fileID
	})
	paths, err = Open(Options{Type: TypeOpen, Directory: "/tmp"})
	if err != nil || len(paths) != 1 || paths[0] != "/tmp/gtk4.txt" {
		t.Fatalf("Open gtk4 = %v, %v", paths, err)
	}
	paths, err = Open(Options{Type: TypeOpenMultiple})
	if err != nil || len(paths) != 1 || paths[0] != "/tmp/gtk4.txt" {
		t.Fatalf("OpenMultiple gtk4 = %v, %v", paths, err)
	}

	// Native dialog construction failures / cancellations.
	stubVar(t, &gtkFileChooserNativeNew, func(title string, parent uintptr, action int, accept, cancel string) uintptr { return 0 })
	if paths, err := Open(Options{}); err != nil || paths != nil {
		t.Fatalf("Open with nil dialog = %v, %v", paths, err)
	}
	stubVar(t, &gtkFileChooserNativeNew, func(title string, parent uintptr, action int, accept, cancel string) uintptr { return 1 })
	stubVar(t, &gtkNativeDialogShow, func(dialog uintptr) {
		responseMu.Lock()
		for _, st := range responseStates {
			st.response = 0
			st.done = true
		}
		responseMu.Unlock()
	})
	if paths, err := Open(Options{}); err != nil || paths != nil {
		t.Fatalf("Open cancelled = %v, %v", paths, err)
	}
	if _, err := Open(Options{Type: "bogus"}); err == nil {
		t.Fatal("expected error for unknown dialog type")
	}
	runtime.KeepAlive(cstrs)
}

func TestDialogHelpers(t *testing.T) {
	if got := normalizeExtensions([]string{".PNG", "jpg"}); len(got) != 2 || got[0] != "PNG" {
		t.Fatalf("normalizeExtensions = %v", got)
	}
	if normalizeExtensions([]string{"*"}) != nil || normalizeExtensions(nil) != nil {
		t.Fatal("wildcards/empty extensions must be rejected")
	}
	if got := extensionList(Options{Filters: []FileFilter{{Extensions: []string{".png"}}}}); len(got) != 1 || got[0] != "png" {
		t.Fatalf("extensionList filters = %v", got)
	}
	if got := extensionList(Options{Extensions: []string{"txt"}}); len(got) != 1 || got[0] != "txt" {
		t.Fatalf("extensionList fallback = %v", got)
	}
	if onePath("") != nil || len(onePath("a")) != 1 {
		t.Fatal("onePath mismatch")
	}
	if firstOrEmpty(nil) != "" || firstOrEmpty([]string{"x", "y"}) != "x" {
		t.Fatal("firstOrEmpty mismatch")
	}
	if cstr(0) != "" || ptr(0) != nil {
		t.Fatal("nil pointer helpers must return zero values")
	}
}
