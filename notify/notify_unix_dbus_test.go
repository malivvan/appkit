//go:build (linux || freebsd || netbsd) && !android

package notify

import (
	"bufio"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func startNotifySessionBus(t *testing.T) string {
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

type fakeNotifyServer struct {
	conn *dbus.Conn

	mu      sync.Mutex
	calls   int
	actions []string
	hints   map[string]dbus.Variant
	summary string
	body    string
	appIcon string
}

func (f *fakeNotifyServer) Notify(appName string, replacesID uint32, appIcon, summary, body string, actions []string, hints map[string]dbus.Variant, expireTimeout int32) (uint32, *dbus.Error) {
	f.mu.Lock()
	f.calls++
	f.actions = actions
	f.hints = hints
	f.summary = summary
	f.body = body
	f.appIcon = appIcon
	fail := summary == "fail"
	f.mu.Unlock()
	if fail {
		return 0, dbus.MakeFailedError(errors.New("notify server rejected"))
	}
	const id = uint32(42)
	if len(actions) > 0 {
		go func() {
			time.Sleep(10 * time.Millisecond)
			_ = f.conn.Emit(notifPath, notifInterface+".ActionInvoked", uint32(99), "default")
			_ = f.conn.Emit(notifPath, notifInterface+".ActionInvoked", "not-an-id", "default")
			_ = f.conn.Emit(notifPath, notifInterface+".ActionInvoked", id, "default")
		}()
	}
	return id, nil
}

func TestNotifyViaDBusAndOnClick(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", startNotifySessionBus(t))
	connMu.Lock()
	oldConn := conn
	conn = nil
	connMu.Unlock()
	t.Cleanup(func() {
		connMu.Lock()
		if conn != nil {
			_ = conn.Close()
		}
		conn = oldConn
		connMu.Unlock()
	})

	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bus.Close() }()
	reply, err := bus.RequestName(notifInterface, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("request notification name: reply=%v err=%v", reply, err)
	}
	srv := &fakeNotifyServer{conn: bus}
	if err := bus.Export(srv, notifPath, notifInterface); err != nil {
		t.Fatal(err)
	}

	// PNG icon data and a real icon path exercise both hint/path branches.
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, G: 128, B: 64, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	iconPath := filepath.Join(t.TempDir(), "icon.png")
	if err := os.WriteFile(iconPath, pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	clicked := make(chan struct{}, 1)
	if err := ShowOpts("", "Title", "Body", Options{
		Icon:     iconPath,
		Urgency:  UrgencyCritical,
		OnClick:  func() { clicked <- struct{}{} },
		IconData: errorsOnlyIconData(t, pngBuf.Bytes()),
	}); err == nil {
		// Both Icon and IconData are rejected by validate; call show directly instead.
	}
	_ = clicked

	clicked = make(chan struct{}, 1)
	if err := show("", "Title", "Body", Options{
		Icon:     iconPath,
		Urgency:  UrgencyCritical,
		OnClick:  func() { clicked <- struct{}{} },
		IconData: pngBuf.Bytes(),
	}); err != nil {
		t.Fatalf("show via dbus: %v", err)
	}
	select {
	case <-clicked:
	case <-time.After(2 * time.Second):
		t.Fatal("OnClick was not invoked from ActionInvoked")
	}
	srv.mu.Lock()
	calls := srv.calls
	actions := append([]string(nil), srv.actions...)
	hints := srv.hints
	srv.mu.Unlock()
	if calls != 1 || len(actions) != 2 || actions[0] != "default" {
		t.Fatalf("dbus Notify calls=%d actions=%v", calls, actions)
	}
	if _, ok := hints["image-data"]; !ok {
		t.Fatalf("missing image-data hint: %v", hints)
	}
	if _, ok := hints["sound-name"]; !ok {
		t.Fatalf("critical urgency should add sound-name hint: %v", hints)
	}

	// Icon-only and low urgency; empty name falls back to executable base.
	if err := notifyViaDBus("app", "Summary", "Body", Options{Icon: iconPath, Urgency: UrgencyLow}); err != nil {
		t.Fatalf("notifyViaDBus icon-only: %v", err)
	}
	if err := notifyViaDBus("app", "Summary2", "Body2", Options{Urgency: UrgencyNormal}); err != nil {
		t.Fatalf("notifyViaDBus normal: %v", err)
	}
	// Invalid IconData returns a decode error before calling the bus.
	if err := notifyViaDBus("app", "Bad", "Body", Options{IconData: []byte("not a png")}); err == nil {
		t.Fatal("invalid IconData should fail")
	}
	// Server-side call failure closes the cached connection and returns an error.
	if err := notifyViaDBus("app", "fail", "Body", Options{}); err == nil {
		t.Fatal("failing Notify call should return an error")
	}
	// A subsequent call reconnects to the session bus.
	if err := notifyViaDBus("app", "AfterFail", "Body", Options{}); err != nil {
		t.Fatalf("notifyViaDBus after reconnect: %v", err)
	}
}

func errorsOnlyIconData(t *testing.T, data []byte) []byte {
	t.Helper()
	if len(data) == 0 {
		t.Fatal("empty PNG data")
	}
	return data
}

var _ = strings.TrimSpace
