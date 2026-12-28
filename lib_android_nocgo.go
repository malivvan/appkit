//go:build android && !cgo

package appkit

// This file keeps GOOS=android builds compiling without cgo (used by the
// Android build tool's overlay/asset generation steps). A real Android app is
// always built with CGO_ENABLED=1 — see lib_android.go for the JNI bridge.

import (
	"sync"
	"unsafe"
)

var (
	androidMainFunc func()
	androidMainLock sync.Mutex

	androidWake = make(chan struct{}, 1)
)

// RegisterAndroidMain registers the main function to run when the Android app
// starts. Call it from init() in your main package (main_android.gen.go does).
func RegisterAndroidMain(mainFunc func()) {
	androidMainLock.Lock()
	defer androidMainLock.Unlock()
	androidMainFunc = mainFunc
}

// --- Go→Java bridge stubs (no JNI without cgo) ------------------------------

func androidBridgeString(_ string) (string, bool)          { return "", false }
func androidBridgeStringString(_, _ string) (string, bool) { return "", false }
func androidBridgeVoid(_ string)                           {}
func androidBridgeVoidString(_, _ string)                  {}
func androidBridgeVoidInt(_ string, _ int)                 {}
func androidBridgeVoidIntString(_ string, _ int, _ string) {}
func androidBridgeBool(_ string) bool                      { return false }
func executeJavaScript(_ string)                           {}

// --- platform hooks ---------------------------------------------------------

func ensureInit() error       { return nil }
func platformBackend() string { return "android" }

func newView(_ *View, _ contentFunc) (*webview, error) {
	return nil, ErrUnsupported
}

func pumpUI() { <-androidWake }

func wakeUI() {
	select {
	case androidWake <- struct{}{}:
	default:
	}
}

func openURL(_ string) error { return ErrUnsupported }

// --- webview engine stubs ---------------------------------------------------

type webview struct {
	mu             sync.Mutex
	bindings       map[string]binding
	events         *events
	calls          workQueue
	replies        replyQueue
	replyOnce      sync.Once
	replyWake      chan struct{}
	replyDone      chan struct{}
	replyStopped   chan struct{}
	replyStopOnce  sync.Once
	eventsGlobal   string
	onReady        func()
	onReadyFired   bool
	serve          contentFunc
	userScriptSrcs []string
	contentBase    string
	contentOrigin  string
	transient      *localServer
	view           *View
	security       *viewSecurity
}

func (w *webview) BindBatch([]bindItem) error { return ErrUnsupported }
func (w *webview) Unbind(string) error        { return ErrUnsupported }
func (w *webview) Init(string)                {}
func (w *webview) Eval(string)                {}
func (w *webview) evalReplyBatch(string)      {}
func (w *webview) Dispatch(f func())          { f() }
func (w *webview) Navigate(string)            {}
func (w *webview) Window() unsafe.Pointer     { return nil }
func (w *webview) Focus()                     {}
func (w *webview) Raise()                     {}
func (w *webview) Show()                      {}
func (w *webview) Hide()                      {}
func (w *webview) Maximize()                  {}
func (w *webview) Minimize()                  {}
func (w *webview) Unminimize()                {}
func (w *webview) Unmaximize()                {}
func (w *webview) Maximized() bool            { return false }
func (w *webview) Terminate()                 {}
func (w *webview) Destroy()                   { w.stopReplies() }
