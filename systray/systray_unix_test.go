//go:build (linux || freebsd || netbsd) && !android

package systray

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
	"unsafe"

	"github.com/godbus/dbus/v5"
)

func TestARGBFromPNG(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.SetRGBA(0, 0, color.RGBA{R: 0x11, G: 0x22, B: 0x33, A: 0xff})
	src.SetRGBA(1, 1, color.RGBA{R: 0xaa, G: 0xbb, B: 0xcc, A: 0xff})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	w, h, argb, err := argbFromPNG(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if w != 2 || h != 2 {
		t.Fatalf("size = %dx%d, want 2x2", w, h)
	}
	if len(argb) != 16 {
		t.Fatalf("argb len = %d, want 16", len(argb))
	}
	if got := argb[0:4]; !bytes.Equal(got, []byte{0xff, 0x11, 0x22, 0x33}) {
		t.Fatalf("first pixel = % x, want ff 11 22 33", got)
	}
	if _, _, _, err := argbFromPNG([]byte("nope")); err == nil {
		t.Fatal("garbage PNG must return an error")
	}
}

func TestItemProperties(t *testing.T) {
	m := &dbusMenuService{}
	sep := m.itemProperties(&itemState{item: Item{Separator: true}})
	if _, ok := sep["type"]; !ok {
		t.Fatalf("separator props = %v", sep)
	}
	sub := m.itemProperties(&itemState{item: Item{Label: "More", Submenu: []Item{{Label: "x"}}, Disabled: true}})
	if v, ok := sub["children-display"]; !ok || v.Value() != "submenu" {
		t.Fatalf("submenu props = %v", sub)
	}
	if v, ok := sub["enabled"]; !ok || v.Value() != false {
		t.Fatalf("disabled submenu enabled = %v", sub["enabled"])
	}
	checked := m.itemProperties(&itemState{item: Item{Label: "Check", Checkbox: true}, checked: true})
	if v, ok := checked["toggle-state"]; !ok || v.Value() != int32(1) {
		t.Fatalf("checked toggle-state = %v", checked["toggle-state"])
	}
	unchecked := m.itemProperties(&itemState{item: Item{Label: "Check", Checkbox: true}})
	if v, ok := unchecked["toggle-state"]; !ok || v.Value() != int32(0) {
		t.Fatalf("unchecked toggle-state = %v", unchecked["toggle-state"])
	}
	plain := m.itemProperties(&itemState{item: Item{Label: "Open", Icon: []byte{1, 2}, Disabled: true}})
	if v, ok := plain["icon-data"]; !ok || len(v.Value().([]byte)) != 2 {
		t.Fatalf("plain props = %v", plain)
	}
	if v, ok := plain["enabled"]; !ok || v.Value() != false {
		t.Fatalf("plain enabled = %v", plain)
	}
}

func buildTestSystray(items []Item) *linuxSystray {
	t := &linuxSystray{menuByID: map[int32]*itemState{}}
	next := int32(1)
	var walk func([]Item)
	walk = func(level []Item) {
		for i := range level {
			it := &level[i]
			st := &itemState{item: *it, checked: it.Checked}
			t.menuByID[next] = st
			next++
			if it.Submenu != nil {
				walk(it.Submenu)
			}
		}
	}
	walk(items)
	t.menuRoot = items
	return t
}

func TestBuildLayoutAndGroupProperties(t *testing.T) {
	items := []Item{
		{Label: "Show"},
		{Separator: true},
		{Label: "More", Submenu: []Item{{Label: "Sub"}}},
	}
	tr := buildTestSystray(items)
	m := &dbusMenuService{tray: tr}

	root := m.buildLayout(0, -1, 0)
	if root.V0 != 0 || len(root.V2) != 3 {
		t.Fatalf("root plan = %+v, want 3 children", root)
	}
	shallow := m.buildLayout(0, 0, 0)
	if len(shallow.V2) != 0 {
		t.Fatalf("maxDepth 0 children = %d, want 0", len(shallow.V2))
	}
	unknown := m.buildLayout(99, -1, 0)
	if unknown.V0 != 99 || len(unknown.V1) != 0 {
		t.Fatalf("unknown plan = %+v", unknown)
	}
	sub := m.buildLayout(3, -1, 0)
	if len(sub.V2) != 1 {
		t.Fatalf("submenu children = %d, want 1", len(sub.V2))
	}

	rev, plan, derr := m.GetLayout(0, -1, nil)
	if derr != nil {
		t.Fatal(derr)
	}
	if plan.V0 != 0 || rev != 0 {
		t.Fatalf("GetLayout = rev %d plan %+v", rev, plan)
	}

	props, derr := m.GetGroupProperties([]int32{0, 1, 99}, nil)
	if derr != nil {
		t.Fatal(derr)
	}
	if len(props) != 2 {
		t.Fatalf("group props = %d, want 2 (root + id 1)", len(props))
	}
}

func TestAdvancePastSubmenu(t *testing.T) {
	m := &dbusMenuService{}
	items := []Item{{Label: "a"}, {Label: "b", Submenu: []Item{{Label: "b1"}, {Label: "b2"}}}, {Label: "c"}}
	if got := m.advancePastSubmenu(items, 10); got != 15 {
		t.Fatalf("advancePastSubmenu = %d, want 15", got)
	}
}

func TestMenuEventClick(t *testing.T) {
	clicked := 0
	tr := buildTestSystray([]Item{{Label: "Open", OnClick: func() { clicked++ }}})
	m := &dbusMenuService{tray: tr}

	if err := m.Event(1, "not-clicked", dbus.MakeVariant(""), 0); err != nil {
		t.Fatal(err)
	}
	if clicked != 0 {
		t.Fatal("non-clicked event must not run the callback")
	}
	if err := m.Event(1, "clicked", dbus.MakeVariant(""), 0); err != nil {
		t.Fatal(err)
	}
	if clicked != 1 {
		t.Fatalf("clicked count = %d, want 1", clicked)
	}
	if err := m.Event(99, "clicked", dbus.MakeVariant(""), 0); err != nil {
		t.Fatal(err)
	}

	ids, derr := m.EventGroup([]menuEvent{{ID: 1, EventID: "clicked"}})
	if derr != nil || len(ids) != 0 {
		t.Fatalf("EventGroup = %v %v", ids, derr)
	}
	if v, derr := m.AboutToShow(0); v || derr != nil {
		t.Fatalf("AboutToShow = %v %v", v, derr)
	}
	if a, b, derr := m.AboutToShowGroup([]int32{1}); len(a) != 0 || len(b) != 0 || derr != nil {
		t.Fatalf("AboutToShowGroup = %v %v %v", a, b, derr)
	}
}

func TestSNIServiceCallbacks(t *testing.T) {
	var click, dbl, right int
	tr := &linuxSystray{
		onClickFn:       func() { click++ },
		onDoubleClickFn: func() { dbl++ },
		onRightClickFn:  func() { right++ },
	}
	s := &sniService{tray: tr}
	_ = s.Activate(0, 0)
	_ = s.SecondaryActivate(0, 0)
	_ = s.ContextMenu(0, 0)
	_ = s.Scroll(0, "up")
	if click != 1 || dbl != 1 || right != 1 {
		t.Fatalf("callbacks = %d %d %d, want 1 1 1", click, dbl, right)
	}

	empty := &sniService{tray: &linuxSystray{}}
	_ = empty.Activate(0, 0)
	_ = empty.SecondaryActivate(0, 0)
	_ = empty.ContextMenu(0, 0)
}

func TestMenuUnsupported(t *testing.T) {
	items := []Item{
		{
			Label:   "File",
			Submenu: []Item{{Label: "Quit", OnClick: func() {}}},
		},
	}
	if err := SetMenu("test", items); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("SetMenu error = %v, want ErrUnsupported", err)
	}
	var dummy byte
	if err := AttachMenu(unsafe.Pointer(&dummy), items); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("AttachMenu error = %v, want ErrUnsupported", err)
	}
	if err := ShowContextMenu(items); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ShowContextMenu error = %v, want ErrUnsupported", err)
	}
	if err := ShowContextMenuAt(items, 10, 20); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ShowContextMenuAt error = %v, want ErrUnsupported", err)
	}
	RemoveMenu() // must not panic
}
