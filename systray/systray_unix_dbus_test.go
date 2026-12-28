//go:build (linux || freebsd || netbsd) && !android

package systray

import (
	"bufio"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func startTestSessionBus(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not available")
	}
	cmd := exec.Command(bin, "--session", "--print-address=1", "--nofork")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start dbus-daemon: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	sc := bufio.NewScanner(out)
	if !sc.Scan() {
		t.Fatalf("dbus-daemon printed no address: %v", sc.Err())
	}
	return sc.Text()
}

func testSystrayPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func resetLinuxSystray(t *testing.T) {
	t.Helper()
	linuxMu.Lock()
	if linuxT != nil {
		linuxT.destroy()
		linuxT = nil
	}
	linuxMu.Unlock()
}

func TestSessionBusSystrayLifecycle(t *testing.T) {
	// No session bus: Set reports the connection error.
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/appkit-dbus-test")
	if err := Set("x", nil, Config{}); err == nil {
		t.Fatal("Set without a session bus should fail")
	}

	t.Setenv("DBUS_SESSION_BUS_ADDRESS", startTestSessionBus(t))
	icon := testSystrayPNG(t)

	// Empty id, no icon and Title fallback tooltip.
	if err := Set("", nil, Config{Title: "Systray Title"}); err != nil {
		t.Fatalf("Set fallback: %v", err)
	}
	if err := Set("again", nil, Config{}); err != ErrAlreadyRunning {
		t.Fatalf("second Set = %v, want ErrAlreadyRunning", err)
	}
	Remove()
	resetLinuxSystray(t)

	clicked := 0
	cfg := Config{
		Tooltip: "tip",
		Title:   "title",
		OnClick: func() {},
		Items: []Item{
			{Label: "Open", Icon: []byte{1, 2}, OnClick: func() { clicked++ }},
			{Separator: true},
			{Label: "Check", Checkbox: true, Checked: true, OnClick: func() { clicked++ }},
			{Label: "Disabled", Disabled: true},
			{Label: "More", Submenu: []Item{{Label: "Sub"}}},
		},
	}
	if err := Set("appkit-test-tray", icon, cfg); err != nil {
		t.Fatalf("Set: %v", err)
	}
	defer resetLinuxSystray(t)
	if x, y, w, h := Bounds(); x != 0 || y != 0 || w != 0 || h != 0 {
		t.Fatalf("Bounds = %d,%d,%d,%d", x, y, w, h)
	}
	linuxMu.Lock()
	tr := linuxT
	linuxMu.Unlock()
	if tr == nil {
		t.Fatal("Set did not install the tray")
	}
	if err := tr.setIcon([]byte("not a png")); err == nil {
		t.Fatal("setIcon accepted invalid PNG data")
	}
	if err := tr.setIcon(icon); err != nil {
		t.Fatalf("setIcon: %v", err)
	}
	tr.setTooltip("updated")
	tr.setMenu(cfg.Items)

	// Toggle a checkbox item through the dbusmenu service (publishes state
	// updates over the live connection).
	var checkID int32
	tr.mu.RLock()
	for id, st := range tr.menuByID {
		if st.item.Checkbox {
			checkID = id
			break
		}
	}
	tr.mu.RUnlock()
	svc := &dbusMenuService{tray: tr}
	if err := svc.Event(checkID, "clicked", dbus.MakeVariant(""), 0); err != nil {
		t.Fatal(err)
	}
	if err := svc.Event(checkID, "clicked", dbus.MakeVariant(""), 0); err != nil {
		t.Fatal(err)
	}
	if err := svc.Event(9999, "clicked", dbus.MakeVariant(""), 0); err != nil {
		t.Fatal(err)
	}
	if clicked != 2 {
		t.Fatalf("clicked = %d, want 2 (Check toggled twice)", clicked)
	}

	// Run/Stop lifecycle.
	Remove()
	resetLinuxSystray(t)
	done := make(chan error, 1)
	go func() { done <- Run("appkit-run-tray", icon, Config{Items: cfg.Items}) }()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		linuxMu.Lock()
		started := linuxT != nil
		linuxMu.Unlock()
		if started {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	Stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after Stop")
	}
}
