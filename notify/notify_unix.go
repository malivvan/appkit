//go:build (linux || freebsd || netbsd) && !android

package notify

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/godbus/dbus/v5"
)

const (
	notifInterface = "org.freedesktop.Notifications"
	notifPath      = "/org/freedesktop/Notifications"

	kdialogPopupSeconds = 5
)

const (
	evSnd   = 0x12
	sndTone = 0x02
)

var (
	connMu sync.Mutex
	conn   *dbus.Conn
)

type iconPayload struct {
	Width         int32
	Height        int32
	RowStride     int32
	HasAlpha      bool
	BitsPerSample int32
	Channels      int32
	Data          []byte
}

type keyboardEvent struct {
	Time  syscall.Timeval
	Type  uint16
	Code  uint16
	Value int32
}

func sessionBus() (*dbus.Conn, error) {
	connMu.Lock()
	defer connMu.Unlock()
	if conn != nil {
		if conn.Connected() {
			return conn, nil
		}
		_ = conn.Close()
		conn = nil
	}
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("notify: connect to session bus: %w", err)
	}
	conn = c
	return conn, nil
}

func show(name, title, message string, opts Options) error {
	if name == "" {
		name = filepath.Base(os.Args[0])
	}
	err := notifyViaDBus(name, title, message, opts)
	if err == nil {
		return nil
	}
	err1 := notifySendCLI(name, title, message, opts)
	if err1 == nil {
		return nil
	}
	err2 := kdialogAlert(title, message, opts)
	if err2 == nil {
		return nil
	}
	return fmt.Errorf("%w: session bus: %v; notify-send: %v; kdialog: %v",
		ErrUnavailable, err, err1, err2)
}

func notifyViaDBus(name, title, message string, opts Options) error {
	c, err := sessionBus()
	if err != nil {
		return err
	}
	appIcon := opts.Icon
	if appIcon != "" {
		if _, err := os.Stat(appIcon); err == nil {
			appIcon, _ = filepath.Abs(appIcon)
		}
	}
	level := opts.Urgency.level()
	hints := map[string]dbus.Variant{
		"urgency": dbus.MakeVariant(byte(level)),
	}
	if level == 2 {
		hints["sound-name"] = dbus.MakeVariant("bell")
	}
	if len(opts.IconData) > 0 {
		rgba, err := rgbaFromPNG(opts.IconData)
		if err != nil {
			return fmt.Errorf("notify: decode Options.IconData: %w", err)
		}
		hints["image-data"] = dbus.MakeVariant(iconPayloadHint(rgba))
	}
	obj := c.Object(notifInterface, notifPath)
	actions := []string{}
	if opts.OnClick != nil {
		// Declaring a "default" action makes the notification clickable; the
		// server emits ActionInvoked when the user activates it.
		actions = []string{"default", "Open"}
	}
	call := obj.Call(notifInterface+".Notify", 0,
		name,
		uint32(0),
		appIcon,
		title,
		message,
		actions,
		hints,
		int32(-1),
	)
	if call.Err != nil {
		connMu.Lock()
		if conn == c {
			_ = conn.Close()
			conn = nil
		}
		connMu.Unlock()
		return fmt.Errorf("notify: %w", call.Err)
	}
	if opts.OnClick != nil {
		var id uint32
		if err := call.Store(&id); err == nil {
			go waitNotificationAction(c, id, opts.OnClick)
		}
	}
	return nil
}

// waitNotificationAction listens for the ActionInvoked signal for one
// notification id and runs onClick when its "default" action fires.
func waitNotificationAction(c *dbus.Conn, id uint32, onClick func()) {
	ch := make(chan *dbus.Signal, 4)
	c.Signal(ch)
	defer c.RemoveSignal(ch)
	_ = c.AddMatchSignal(dbus.WithMatchInterface(notifInterface))
	defer func() { _ = c.RemoveMatchSignal(dbus.WithMatchInterface(notifInterface)) }()
	for sig := range ch {
		if sig.Name != notifInterface+".ActionInvoked" || len(sig.Body) < 2 {
			continue
		}
		nid, ok := sig.Body[0].(uint32)
		if !ok || nid != id {
			continue
		}
		if action, ok := sig.Body[1].(string); ok && action == "default" {
			onClick()
		}
		return
	}
}

func notifySendCLI(name, title, message string, opts Options) error {
	bin, err := exec.LookPath("notify-send")
	if err != nil {
		return err
	}
	icon, cleanup, err := iconPathForCLI(opts)
	if err != nil {
		return err
	}
	defer cleanup()
	args := []string{title, message, "-a", name}
	if icon != "" {
		args = append(args, "-i", icon)
	}
	args = append(args, "-t", "-1", "-u", urgencyLabel(opts.Urgency.level()))
	return exec.Command(bin, args...).Run()
}

func kdialogAlert(title, message string, opts Options) error {
	bin, err := exec.LookPath("kdialog")
	if err != nil {
		return err
	}
	icon, cleanup, err := iconPathForCLI(opts)
	if err != nil {
		return err
	}
	defer cleanup()
	args := []string{"--title", title, "--passivepopup", message, strconv.Itoa(kdialogPopupSeconds)}
	if icon != "" {
		args = append(args, "--icon", icon)
	}
	return exec.Command(bin, args...).Run()
}

func iconPayloadHint(img *image.RGBA) iconPayload {
	b := img.Bounds()
	height := b.Dy()
	stride := img.Stride
	data := img.Pix
	if stride*height < len(data) {
		data = data[:stride*height]
	}
	return iconPayload{
		Width:         int32(b.Dx()),
		Height:        int32(height),
		RowStride:     int32(stride),
		HasAlpha:      true,
		BitsPerSample: 8,
		Channels:      4,
		Data:          data,
	}
}

func rgbaFromPNG(data []byte) (*image.RGBA, error) {
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if img, ok := src.(*image.RGBA); ok {
		return img, nil
	}
	b := src.Bounds()
	img := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
	return img, nil
}

func iconPathForCLI(opts Options) (icon string, cleanup func(), err error) {
	cleanup = func() {}
	if len(opts.IconData) > 0 {
		f, err := os.CreateTemp("", "appkit-notify-*.png")
		if err != nil {
			return "", cleanup, fmt.Errorf("notify: write Options.IconData to temp file: %w", err)
		}
		if _, err := f.Write(opts.IconData); err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			return "", cleanup, fmt.Errorf("notify: write Options.IconData to temp file: %w", err)
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(f.Name())
			return "", cleanup, fmt.Errorf("notify: write Options.IconData to temp file: %w", err)
		}
		return f.Name(), func() { _ = os.Remove(f.Name()) }, nil
	}
	if opts.Icon != "" {
		if _, err := os.Stat(opts.Icon); err == nil {
			icon, _ = filepath.Abs(opts.Icon)
		} else {
			icon = opts.Icon
		}
	}
	return icon, cleanup, nil
}

func urgencyLabel(level int) string {
	switch level {
	case 0:
		return "low"
	case 2:
		return "critical"
	default:
		return "normal"
	}
}

func beep(freq float64, duration int) error {
	if freq == 0 {
		freq = DefaultFreq
	} else if freq > 20000 {
		freq = 20000
	} else if freq < 0 {
		freq = DefaultFreq
	}
	if duration == 0 {
		duration = DefaultDuration
	}

	f, err := os.OpenFile("/dev/input/by-path/platform-pcspkr-event-spkr", os.O_WRONLY, 0644)
	if err != nil {
		if _, err := os.Stdout.Write([]byte{7}); err != nil {
			return fmt.Errorf("notify: beep: write bell to stdout: %w", err)
		}
		return nil
	}
	defer func() { _ = f.Close() }()

	ev := keyboardEvent{Type: evSnd, Code: sndTone, Value: int32(freq)}
	raw := *(*[unsafe.Sizeof(ev)]byte)(unsafe.Pointer(&ev))

	if _, err := f.Write(raw[:]); err != nil {
		return fmt.Errorf("notify: beep: write tone start to pcspkr: %w", err)
	}

	time.Sleep(time.Duration(duration) * time.Millisecond)

	ev.Value = 0
	raw = *(*[unsafe.Sizeof(ev)]byte)(unsafe.Pointer(&ev))
	if _, err := f.Write(raw[:]); err != nil {
		return fmt.Errorf("notify: beep: write tone stop to pcspkr: %w", err)
	}
	return nil
}

func alertSound() error {
	return beep(DefaultFreq, DefaultDuration)
}
