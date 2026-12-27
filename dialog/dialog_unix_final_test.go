//go:build (linux || freebsd || netbsd) && !android

package dialog

import (
	"testing"
)

func finalStub[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func TestDialogFinalBranches(t *testing.T) {
	finalStub(t, &gtkReadyCheck, func() bool { return true })
	finalStub(t, &gtk4, true)
	finalStub(t, &gSignalConnectData, func(instance uintptr, signal string, handler, data, destroy, flags uintptr) uint64 { return 1 })
	finalStub(t, &gtkNativeDialogSetModal, func(dialog uintptr, modal bool) {})
	finalStub(t, &gtkNativeDialogHide, func(dialog uintptr) {})
	finalStub(t, &gObjectUnref, func(obj uintptr) {})
	finalStub(t, &gFree, func(p uintptr) {})
	finalStub(t, &gFileNewForPath, func(path string) uintptr { return 0 })
	finalStub(t, &gtkFileChooserSetCurrentFolder4, func(chooser, file, err uintptr) bool { return true })
	finalStub(t, &gtkFileFilterNew, func() uintptr { return 2 })
	finalStub(t, &gtkFileFilterSetName, func(filter uintptr, name string) {})
	finalStub(t, &gtkFileFilterAddPattern, func(filter uintptr, pattern string) {})
	finalStub(t, &gtkFileChooserAddFilter, func(chooser, filter uintptr) {})
	finalStub(t, &gtkNativeDialogShow, func(dialog uintptr) {
		responseMu.Lock()
		for _, st := range responseStates {
			st.response = gtkResponseAccept
			st.done = true
		}
		responseMu.Unlock()
	})
	finalStub(t, &gtkFileChooserNativeNew, func(title string, parent uintptr, action int, accept, cancel string) uintptr { return 1 })
	finalStub(t, &gtkFileChooserGetFile, func(chooser uintptr) uintptr { return 0 })
	finalStub(t, &gtkFileChooserGetFiles, func(chooser uintptr) uintptr { return 0 })
	finalStub(t, &gListModelGetNItems, func(model uintptr) uint32 { return 0 })
	finalStub(t, &gListModelGetItem, func(model uintptr, pos uint32) uintptr { return 0 })
	finalStub(t, &gtkFileChooserSetSelectMultiple, func(chooser uintptr, multiple bool) {})
	finalStub(t, &gtkFileChooserSetCurrentName, func(chooser uintptr, name string) {})
	finalStub(t, &gtkFileChooserSetCurrentFolder, func(chooser uintptr, path string) bool { return true })
	finalStub(t, &gtkFileChooserGetFilename, func(chooser uintptr) uintptr { return 0 })
	finalStub(t, &gtkFileChooserGetFilenames, func(chooser uintptr) uintptr { return 0 })
	finalStub(t, &gSListFree, func(list uintptr) {})

	// Nil selection paths.
	if paths, err := Open(Options{Type: TypeOpen}); err != nil || paths != nil {
		t.Fatalf("Open nil selection = %v, %v", paths, err)
	}
	if paths, err := Open(Options{Type: TypeOpenMultiple}); err != nil || paths != nil {
		t.Fatalf("OpenMultiple nil selection = %v, %v", paths, err)
	}
	if paths, err := Open(Options{Type: TypeSave, Directory: "/tmp"}); err != nil || paths != nil {
		t.Fatalf("Save nil selection = %v, %v", paths, err)
	}
	if paths, err := Open(Options{Type: TypeDirectory}); err != nil || paths != nil {
		t.Fatalf("Directory nil selection = %v, %v", paths, err)
	}
	// GTK3 nil selection paths.
	finalStub(t, &gtk4, false)
	if paths, err := Open(Options{Type: TypeOpen}); err != nil || paths != nil {
		t.Fatalf("GTK3 Open nil selection = %v, %v", paths, err)
	}
	if paths, err := Open(Options{Type: TypeOpenMultiple}); err != nil || paths != nil {
		t.Fatalf("GTK3 OpenMultiple nil selection = %v, %v", paths, err)
	}

	// Filter helpers with unnamed/invalid filters and empty extension sets.
	finalStub(t, &gtk4, true)
	addFilters(1, []FileFilter{{}, {Name: "Text", Extensions: []string{".txt"}}, {Name: "Bad", Extensions: []string{"*"}}})
	addExtensionFilter(1, []string{"*"})
}
