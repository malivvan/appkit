//go:build android && cgo

package appkit

/*
#include <jni.h>
#include <stdlib.h>
#include <string.h>
#include <android/log.h>

// Global JavaVM reference for thread attachment.
static JavaVM* g_jvm = NULL;

// Global reference to the AppkitBridge object (must be a global ref).
static jobject g_bridge = NULL;

// Cached method ID for the hot executeJavaScript path.
static jmethodID g_executeJsMethod = NULL;

// Verbose (debug) logging toggle.
static int g_verbose = 0;
static void appkit_set_verbose(int v) { g_verbose = v; }

#define AKLOGD(...) do { if (g_verbose) __android_log_print(ANDROID_LOG_DEBUG, "Appkit", __VA_ARGS__); } while (0)
#define AKLOGE(...) __android_log_print(ANDROID_LOG_ERROR, "Appkit", __VA_ARGS__)

static void appkit_log(int prio, const char* msg) {
    __android_log_write(prio, "Appkit", msg);
}

static const char* jstringToC(JNIEnv *env, jstring jstr) {
    if (jstr == NULL) return NULL;
    return (*env)->GetStringUTFChars(env, jstr, NULL);
}

static void releaseJString(JNIEnv *env, jstring jstr, const char* cstr) {
    if (jstr != NULL && cstr != NULL) {
        (*env)->ReleaseStringUTFChars(env, jstr, cstr);
    }
}

static jbyteArray createByteArray(JNIEnv *env, const void* data, int len) {
    jbyteArray arr = (*env)->NewByteArray(env, len < 0 ? 0 : len);
    if (arr != NULL && data != NULL && len > 0) {
        (*env)->SetByteArrayRegion(env, arr, 0, len, (const jbyte*)data);
    }
    return arr;
}

static jstring createJString(JNIEnv *env, const char* str) {
    if (str == NULL) return NULL;
    return (*env)->NewStringUTF(env, str);
}

static void storeBridgeRef(JNIEnv *env, jobject bridge) {
    if ((*env)->GetJavaVM(env, &g_jvm) != 0) {
        AKLOGE("storeBridgeRef: GetJavaVM failed");
        return;
    }
    g_bridge = (*env)->NewGlobalRef(env, bridge);
    if (g_bridge == NULL) {
        AKLOGE("storeBridgeRef: NewGlobalRef failed");
        return;
    }
    jclass bridgeClass = (*env)->GetObjectClass(env, g_bridge);
    if (bridgeClass != NULL) {
        g_executeJsMethod = (*env)->GetMethodID(env, bridgeClass, "executeJavaScript", "(Ljava/lang/String;)V");
        (*env)->DeleteLocalRef(env, bridgeClass);
    }
}

static JNIEnv* appkitGetEnv(int* needsDetach) {
    *needsDetach = 0;
    if (g_jvm == NULL) return NULL;
    JNIEnv* env = NULL;
    jint r = (*g_jvm)->GetEnv(g_jvm, (void**)&env, JNI_VERSION_1_6);
    if (r == JNI_EDETACHED) {
        if ((*g_jvm)->AttachCurrentThread(g_jvm, &env, NULL) != 0) {
            AKLOGE("appkitGetEnv: AttachCurrentThread failed");
            return NULL;
        }
        *needsDetach = 1;
    } else if (r != JNI_OK) {
        AKLOGE("appkitGetEnv: GetEnv failed: %d", (int)r);
        return NULL;
    }
    return env;
}

static void appkitReleaseEnv(int needsDetach) {
    if (needsDetach && g_jvm != NULL) {
        (*g_jvm)->DetachCurrentThread(g_jvm);
    }
}

static void clearException(JNIEnv* env, const char* where) {
    if ((*env)->ExceptionCheck(env)) {
        AKLOGE("Java exception in %s", where);
        (*env)->ExceptionDescribe(env);
        (*env)->ExceptionClear(env);
    }
}

static char* callBridgeStringMethod(const char* name) {
    if (g_bridge == NULL) return NULL;
    int detach = 0;
    JNIEnv* env = appkitGetEnv(&detach);
    if (env == NULL) return NULL;
    char* result = NULL;
    jclass cls = (*env)->GetObjectClass(env, g_bridge);
    if (cls != NULL) {
        jmethodID mid = (*env)->GetMethodID(env, cls, name, "()Ljava/lang/String;");
        if (mid != NULL) {
            jstring jresult = (jstring)(*env)->CallObjectMethod(env, g_bridge, mid);
            clearException(env, name);
            if (jresult != NULL) {
                const char* chars = (*env)->GetStringUTFChars(env, jresult, NULL);
                if (chars != NULL) {
                    result = strdup(chars);
                    (*env)->ReleaseStringUTFChars(env, jresult, chars);
                }
                (*env)->DeleteLocalRef(env, jresult);
            }
        } else {
            clearException(env, name);
        }
        (*env)->DeleteLocalRef(env, cls);
    }
    appkitReleaseEnv(detach);
    return result;
}

static char* callBridgeStringStringMethod(const char* name, const char* arg) {
    if (g_bridge == NULL) return NULL;
    int detach = 0;
    JNIEnv* env = appkitGetEnv(&detach);
    if (env == NULL) return NULL;
    char* result = NULL;
    jclass cls = (*env)->GetObjectClass(env, g_bridge);
    if (cls != NULL) {
        jmethodID mid = (*env)->GetMethodID(env, cls, name, "(Ljava/lang/String;)Ljava/lang/String;");
        if (mid != NULL) {
            jstring jarg = (*env)->NewStringUTF(env, arg);
            jstring jresult = (jstring)(*env)->CallObjectMethod(env, g_bridge, mid, jarg);
            clearException(env, name);
            if (jresult != NULL) {
                const char* chars = (*env)->GetStringUTFChars(env, jresult, NULL);
                if (chars != NULL) {
                    result = strdup(chars);
                    (*env)->ReleaseStringUTFChars(env, jresult, chars);
                }
                (*env)->DeleteLocalRef(env, jresult);
            }
            if (jarg != NULL) (*env)->DeleteLocalRef(env, jarg);
        } else {
            clearException(env, name);
        }
        (*env)->DeleteLocalRef(env, cls);
    }
    appkitReleaseEnv(detach);
    return result;
}

static void callBridgeVoidMethod(const char* name) {
    if (g_bridge == NULL) return;
    int detach = 0;
    JNIEnv* env = appkitGetEnv(&detach);
    if (env == NULL) return;
    jclass cls = (*env)->GetObjectClass(env, g_bridge);
    if (cls != NULL) {
        jmethodID mid = (*env)->GetMethodID(env, cls, name, "()V");
        if (mid != NULL) {
            (*env)->CallVoidMethod(env, g_bridge, mid);
            clearException(env, name);
        } else {
            clearException(env, name);
        }
        (*env)->DeleteLocalRef(env, cls);
    }
    appkitReleaseEnv(detach);
}

static void callBridgeVoidString(const char* name, const char* arg) {
    if (g_bridge == NULL) return;
    int detach = 0;
    JNIEnv* env = appkitGetEnv(&detach);
    if (env == NULL) return;
    jclass cls = (*env)->GetObjectClass(env, g_bridge);
    if (cls != NULL) {
        jmethodID mid = (*env)->GetMethodID(env, cls, name, "(Ljava/lang/String;)V");
        if (mid != NULL) {
            jstring jarg = (*env)->NewStringUTF(env, arg);
            (*env)->CallVoidMethod(env, g_bridge, mid, jarg);
            clearException(env, name);
            if (jarg != NULL) (*env)->DeleteLocalRef(env, jarg);
        } else {
            clearException(env, name);
        }
        (*env)->DeleteLocalRef(env, cls);
    }
    appkitReleaseEnv(detach);
}

static void callBridgeVoidInt(const char* name, int v) {
    if (g_bridge == NULL) return;
    int detach = 0;
    JNIEnv* env = appkitGetEnv(&detach);
    if (env == NULL) return;
    jclass cls = (*env)->GetObjectClass(env, g_bridge);
    if (cls != NULL) {
        jmethodID mid = (*env)->GetMethodID(env, cls, name, "(I)V");
        if (mid != NULL) {
            (*env)->CallVoidMethod(env, g_bridge, mid, (jint)v);
            clearException(env, name);
        } else {
            clearException(env, name);
        }
        (*env)->DeleteLocalRef(env, cls);
    }
    appkitReleaseEnv(detach);
}

static void callBridgeVoidIntString(const char* name, int id, const char* arg) {
    if (g_bridge == NULL) return;
    int detach = 0;
    JNIEnv* env = appkitGetEnv(&detach);
    if (env == NULL) return;
    jclass cls = (*env)->GetObjectClass(env, g_bridge);
    if (cls != NULL) {
        jmethodID mid = (*env)->GetMethodID(env, cls, name, "(ILjava/lang/String;)V");
        if (mid != NULL) {
            jstring jarg = (*env)->NewStringUTF(env, arg);
            (*env)->CallVoidMethod(env, g_bridge, mid, (jint)id, jarg);
            clearException(env, name);
            if (jarg != NULL) (*env)->DeleteLocalRef(env, jarg);
        } else {
            clearException(env, name);
        }
        (*env)->DeleteLocalRef(env, cls);
    }
    appkitReleaseEnv(detach);
}

static int callBridgeBoolMethod(const char* name) {
    if (g_bridge == NULL) return 0;
    int detach = 0;
    JNIEnv* env = appkitGetEnv(&detach);
    if (env == NULL) return 0;
    int result = 0;
    jclass cls = (*env)->GetObjectClass(env, g_bridge);
    if (cls != NULL) {
        jmethodID mid = (*env)->GetMethodID(env, cls, name, "()Z");
        if (mid != NULL) {
            result = (*env)->CallBooleanMethod(env, g_bridge, mid) == JNI_TRUE;
            clearException(env, name);
        } else {
            clearException(env, name);
        }
        (*env)->DeleteLocalRef(env, cls);
    }
    appkitReleaseEnv(detach);
    return result;
}

static void executeJavaScriptOnBridge(const char* js) {
    if (g_bridge == NULL || g_executeJsMethod == NULL || js == NULL) {
        AKLOGE("executeJavaScriptOnBridge: bridge not ready");
        return;
    }
    int detach = 0;
    JNIEnv* env = appkitGetEnv(&detach);
    if (env == NULL) return;
    jstring jJs = (*env)->NewStringUTF(env, js);
    if (jJs != NULL) {
        (*env)->CallVoidMethod(env, g_bridge, g_executeJsMethod, jJs);
        clearException(env, "executeJavaScript");
        (*env)->DeleteLocalRef(env, jJs);
    }
    appkitReleaseEnv(detach);
}
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"
)

const (
	// assetOrigin is the uniform origin App.FS is served from on Android. A
	// WebViewAssetLoader requires https, so this replaces appkit's app:// origin;
	// the host matches the Java WebViewAssetLoader domain.
	assetOrigin = "https://appkit.localhost"

	// defaultURL is the first page loaded when a View leaves URL empty.
	defaultURL = assetOrigin + "/"
)

var androidVerboseLogging = true

func androidLogf(level string, format string, a ...any) {
	var prio C.int
	switch level {
	case "debug":
		prio = 3 // ANDROID_LOG_DEBUG
	case "warn":
		prio = 5 // ANDROID_LOG_WARN
	case "error":
		prio = 6 // ANDROID_LOG_ERROR
	default:
		prio = 4 // ANDROID_LOG_INFO
	}
	msg := C.CString(fmt.Sprintf(format, a...))
	defer C.free(unsafe.Pointer(msg))
	C.appkit_log(prio, msg)
}

func androidDebugLogf(format string, a ...any) {
	if androidVerboseLogging {
		androidLogf("debug", format, a...)
	}
}

var (
	androidMainFunc func()
	androidMainLock sync.Mutex
	androidMainOnce sync.Once

	androidViewMu sync.Mutex
	androidView   *webview

	androidReady     = make(chan struct{})
	androidReadyOnce sync.Once
	androidWake      = make(chan struct{}, 1)
)

func init() {
	platformViewShown = func(*View) {
		androidReadyOnce.Do(func() { close(androidReady) })
	}
}

// waitAndroidReady blocks until the first view is shown (or timeout elapses).
func waitAndroidReady(timeout time.Duration) bool {
	select {
	case <-androidReady:
		return true
	case <-time.After(timeout):
		return false
	}
}

func activeAndroidView() *webview {
	androidViewMu.Lock()
	defer androidViewMu.Unlock()
	return androidView
}

// RegisterAndroidMain registers the main function to be called when the
// Android app starts. Call it from init() in your main package:
//
//	func init() { appkit.RegisterAndroidMain(main) }
func RegisterAndroidMain(mainFunc func()) {
	androidMainLock.Lock()
	defer androidMainLock.Unlock()
	androidMainFunc = mainFunc
}

// --- Go→Java bridge API (mirrors the Java methods on AppkitBridge) -----------

func androidBridgeString(method string) (string, bool) {
	cname := C.CString(method)
	defer C.free(unsafe.Pointer(cname))
	cresult := C.callBridgeStringMethod(cname)
	if cresult == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(cresult))
	return C.GoString(cresult), true
}

func androidBridgeStringString(method, arg string) (string, bool) {
	cname := C.CString(method)
	carg := C.CString(arg)
	defer C.free(unsafe.Pointer(cname))
	defer C.free(unsafe.Pointer(carg))
	cresult := C.callBridgeStringStringMethod(cname, carg)
	if cresult == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(cresult))
	return C.GoString(cresult), true
}

func androidBridgeVoid(method string) {
	cname := C.CString(method)
	defer C.free(unsafe.Pointer(cname))
	C.callBridgeVoidMethod(cname)
}

func androidBridgeVoidString(method, arg string) {
	cname := C.CString(method)
	carg := C.CString(arg)
	defer C.free(unsafe.Pointer(cname))
	defer C.free(unsafe.Pointer(carg))
	C.callBridgeVoidString(cname, carg)
}

func androidBridgeVoidInt(method string, v int) {
	cname := C.CString(method)
	defer C.free(unsafe.Pointer(cname))
	C.callBridgeVoidInt(cname, C.int(v))
}

func androidBridgeVoidIntString(method string, id int, arg string) {
	cname := C.CString(method)
	carg := C.CString(arg)
	defer C.free(unsafe.Pointer(cname))
	defer C.free(unsafe.Pointer(carg))
	C.callBridgeVoidIntString(cname, C.int(id), carg)
}

func androidBridgeBool(method string) bool {
	cname := C.CString(method)
	defer C.free(unsafe.Pointer(cname))
	return C.callBridgeBoolMethod(cname) != 0
}

// executeJavaScript runs script in the WebView via the bridge (any thread).
func executeJavaScript(js string) {
	if js == "" {
		return
	}
	cJs := C.CString(js)
	defer C.free(unsafe.Pointer(cJs))
	C.executeJavaScriptOnBridge(cJs)
}

// --- platform hooks ---------------------------------------------------------

func ensureInit() error       { return nil }
func platformBackend() string { return "android" }

func newView(v *View, serve contentFunc) (*webview, error) {
	androidViewMu.Lock()
	defer androidViewMu.Unlock()
	if androidView != nil {
		return nil, ErrMultipleViews
	}
	w := &webview{
		bindings: map[string]binding{},
		serve:    serve,
		view:     v,
		security: v.sec,
	}
	if serve != nil {
		w.contentOrigin = assetOrigin
	}
	androidView = w
	// The bridge init script is injected at document start by the Java host
	// (nativeGetRuntimeScript); events and binding scripts follow via Init and
	// runtimeScript's bind script.
	w.pushUserScript(buildInitScriptFor(androidBridgePostFn, w.sessionToken()))
	emitAppEvent(EventActivityCreated, "{}")
	return w, nil
}

func pumpUI() { <-androidWake }

func wakeUI() {
	select {
	case androidWake <- struct{}{}:
	default:
	}
}

func openURL(rawurl string) error {
	androidBridgeVoidString("openURL", rawurl)
	return nil
}

// --- webview engine ---------------------------------------------------------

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

const androidBridgePostFn = `function(message) {
  return window.__appkitbridge__.postMessage(message);
}`

func (w *webview) pushUserScript(src string) {
	w.mu.Lock()
	w.userScriptSrcs = append(w.userScriptSrcs, src)
	w.mu.Unlock()
}

// runtimeScript returns the full document-start script: every injected user
// script (bridge init, events) followed by the current binding install script.
// joinScripts terminates each script with a semicolon so adjacent IIFEs can
// never be parsed as a single call expression.
func (w *webview) runtimeScript() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	scripts := append([]string(nil), w.userScriptSrcs...)
	scripts = append(scripts, buildBindScript(w.bindingEntries()))
	return joinScripts(scripts...)
}

func (w *webview) Init(js string)    { w.pushUserScript(js) }
func (w *webview) Eval(js string)    { executeJavaScript(js) }
func (w *webview) Dispatch(f func()) { f() }

func (w *webview) BindBatch(batch []bindItem) error {
	for _, item := range batch {
		if err := w.authorizeBind(item.name); err != nil {
			return err
		}
	}
	prepared, live, err := stageBindings(batch)
	if err != nil {
		return err
	}
	w.mu.Lock()
	for _, p := range prepared {
		replaceBindings(w.bindings, p.entries)
	}
	w.mu.Unlock()
	if len(live) > 0 {
		w.Eval(buildLiveBindScript(live))
	}
	return nil
}

func (w *webview) Unbind(name string) error {
	w.mu.Lock()
	_, exists := w.bindings[name]
	if !exists {
		w.mu.Unlock()
		return errors.New("name not bound")
	}
	for _, n := range []string{name, accessorGetterKey(name), accessorSetterKey(name)} {
		delete(w.bindings, n)
	}
	w.mu.Unlock()
	w.Eval(buildLiveUnbindScript(name))
	return nil
}

func (w *webview) navigateURL(url string) string {
	if url == "" {
		url = defaultURL
	}
	if strings.HasPrefix(url, schemeName+"://") {
		return resolveAppURL(assetOrigin, url)
	}
	return url
}

func (w *webview) Navigate(url string) {
	androidBridgeVoidString("loadURL", w.navigateURL(url))
}

func (w *webview) Window() unsafe.Pointer { return nil }
func (w *webview) Focus()                 {}
func (w *webview) Raise()                 {}
func (w *webview) Show()                  {}
func (w *webview) Hide()                  {}
func (w *webview) Maximize()              {}
func (w *webview) Minimize()              {}
func (w *webview) Unminimize()            {}
func (w *webview) Unmaximize()            {}
func (w *webview) Maximized() bool        { return false }
func (w *webview) Terminate()             {}
func (w *webview) Destroy()               { w.stopReplies() }

func (w *webview) onMessage(body string) {
	var m struct {
		ID      string          `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
		Session string          `json:"session"`
	}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		return
	}
	if !w.bridgeAllowed() {
		return
	}
	if m.Method == methodBindError {
		reportBindFailure(m.Params)
		return
	}
	w.mu.Lock()
	b, ok := w.bindings[m.Method]
	w.mu.Unlock()
	if !ok || b.kind != bindingFunc {
		return
	}
	if !w.sessionOK(m.Session) {
		return
	}
	if err := w.checkScope(m.Method, m.Params); err != nil {
		w.resolve(m.ID, -1, err.Error())
		return
	}
	if !w.calls.do(func() {
		status, result := callBinding(b.fn, m.ID, m.Params)
		w.resolve(m.ID, status, result)
	}) {
		w.resolve(m.ID, -1, jsonQuote("appkit: call queue full"))
	}
}

func (w *webview) evalReplyBatch(js string) {
	w.Eval(js)
}

// --- JNI exports (must match com.malivvan.appkit.AppkitBridge) --------------

//export Java_com_malivvan_appkit_AppkitBridge_nativeInit
func Java_com_malivvan_appkit_AppkitBridge_nativeInit(env *C.JNIEnv, obj C.jobject, bridge C.jobject) {
	C.storeBridgeRef(env, bridge)
	if androidVerboseLogging {
		C.appkit_set_verbose(1)
	}
	androidMainLock.Lock()
	mainFunc := androidMainFunc
	androidMainLock.Unlock()
	androidMainOnce.Do(func() {
		if mainFunc != nil {
			go mainFunc()
		} else {
			androidLogf("error", "No main function registered! Call appkit.RegisterAndroidMain(main) in init()")
		}
	})
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeShutdown
func Java_com_malivvan_appkit_AppkitBridge_nativeShutdown(env *C.JNIEnv, obj C.jobject) {
	if rt := activeRuntime.Load(); rt != nil {
		rt.signalExit()
	}
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeOnStart
func Java_com_malivvan_appkit_AppkitBridge_nativeOnStart(env *C.JNIEnv, obj C.jobject) {
	emitAppEvent(EventActivityStarted, "{}")
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeOnResume
func Java_com_malivvan_appkit_AppkitBridge_nativeOnResume(env *C.JNIEnv, obj C.jobject) {
	emitAppEvent(EventActivityResumed, "{}")
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeOnPause
func Java_com_malivvan_appkit_AppkitBridge_nativeOnPause(env *C.JNIEnv, obj C.jobject) {
	emitAppEvent(EventActivityPaused, "{}")
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeOnStop
func Java_com_malivvan_appkit_AppkitBridge_nativeOnStop(env *C.JNIEnv, obj C.jobject) {
	emitAppEvent(EventActivityStopped, "{}")
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeOnLowMemory
func Java_com_malivvan_appkit_AppkitBridge_nativeOnLowMemory(env *C.JNIEnv, obj C.jobject) {
	emitAppEvent(EventApplicationLowMemory, "{}")
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeIsStrict
func Java_com_malivvan_appkit_AppkitBridge_nativeIsStrict(env *C.JNIEnv, obj C.jobject) C.jboolean {
	if w := activeAndroidView(); w != nil && w.security != nil && w.security.strict {
		return 1
	}
	return 0
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeGetCSP
func Java_com_malivvan_appkit_AppkitBridge_nativeGetCSP(env *C.JNIEnv, obj C.jobject) C.jstring {
	csp := ""
	if w := activeAndroidView(); w != nil && w.security != nil {
		csp = w.security.csp
	}
	ccsp := C.CString(csp)
	defer C.free(unsafe.Pointer(ccsp))
	return C.createJString(env, ccsp)
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeHandleNavigation
func Java_com_malivvan_appkit_AppkitBridge_nativeHandleNavigation(env *C.JNIEnv, obj C.jobject, jurl C.jstring) C.jint {
	cURL := C.jstringToC(env, jurl)
	url := ""
	if cURL != nil {
		url = C.GoString(cURL)
		C.releaseJString(env, jurl, cURL)
	}
	w := activeAndroidView()
	if w == nil {
		return 0
	}
	switch w.decideNavigation(url) {
	case navAllow:
		return 0
	case navBlock:
		return 1
	default:
		return 2
	}
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeOnPageFinished
func Java_com_malivvan_appkit_AppkitBridge_nativeOnPageFinished(env *C.JNIEnv, obj C.jobject, jurl C.jstring) {
	cURL := C.jstringToC(env, jurl)
	url := ""
	if cURL != nil {
		url = C.GoString(cURL)
		C.releaseJString(env, jurl, cURL)
	}
	androidDebugLogf("[JNI] page finished: %s", url)
	if w := activeAndroidView(); w != nil {
		w.markReady()
	}
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeGetRuntimeScript
func Java_com_malivvan_appkit_AppkitBridge_nativeGetRuntimeScript(env *C.JNIEnv, obj C.jobject) C.jstring {
	script := ""
	if waitAndroidReady(10 * time.Second) {
		if w := activeAndroidView(); w != nil {
			script = w.runtimeScript()
		}
	}
	cjs := C.CString(script)
	defer C.free(unsafe.Pointer(cjs))
	return C.createJString(env, cjs)
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeServeAsset
func Java_com_malivvan_appkit_AppkitBridge_nativeServeAsset(env *C.JNIEnv, obj C.jobject, jpath C.jstring, jmethod C.jstring, jheaders C.jstring) C.jbyteArray {
	cPath := C.jstringToC(env, jpath)
	cMethod := C.jstringToC(env, jmethod)
	goPath, goMethod := "", "GET"
	if cPath != nil {
		goPath = C.GoString(cPath)
		C.releaseJString(env, jpath, cPath)
	}
	if cMethod != nil {
		goMethod = C.GoString(cMethod)
		C.releaseJString(env, jmethod, cMethod)
	}
	if !waitAndroidReady(10 * time.Second) {
		androidLogf("error", "[JNI] timeout waiting for app ready, dropping request for %s", goPath)
		return C.createByteArray(env, nil, 0)
	}
	w := activeAndroidView()
	if w == nil || w.serve == nil {
		return C.createByteArray(env, nil, 0)
	}
	if !strings.HasPrefix(goPath, "/") {
		goPath = "/" + goPath
	}
	resp := invokeContentFunc(w.serve, &contentRequest{
		Method: goMethod,
		URL:    assetOrigin + goPath,
	})
	if resp == nil || len(resp.Body) == 0 {
		return C.createByteArray(env, nil, 0)
	}
	return C.createByteArray(env, unsafe.Pointer(&resp.Body[0]), C.int(len(resp.Body)))
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeHandleMessage
func Java_com_malivvan_appkit_AppkitBridge_nativeHandleMessage(env *C.JNIEnv, obj C.jobject, jmessage C.jstring) C.jstring {
	cMessage := C.jstringToC(env, jmessage)
	message := ""
	if cMessage != nil {
		message = C.GoString(cMessage)
		C.releaseJString(env, jmessage, cMessage)
	}
	if w := activeAndroidView(); w != nil {
		w.onMessage(message)
	}
	cresp := C.CString("")
	defer C.free(unsafe.Pointer(cresp))
	return C.createJString(env, cresp)
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeHandleRuntimeCall
func Java_com_malivvan_appkit_AppkitBridge_nativeHandleRuntimeCall(env *C.JNIEnv, obj C.jobject, jpayload C.jstring) C.jstring {
	cPayload := C.jstringToC(env, jpayload)
	payload := ""
	if cPayload != nil {
		payload = C.GoString(cPayload)
		C.releaseJString(env, jpayload, cPayload)
	}
	if w := activeAndroidView(); w != nil {
		w.onMessage(payload)
	}
	cresp := C.CString("")
	defer C.free(unsafe.Pointer(cresp))
	return C.createJString(env, cresp)
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeGetAssetMimeType
func Java_com_malivvan_appkit_AppkitBridge_nativeGetAssetMimeType(env *C.JNIEnv, obj C.jobject, jpath C.jstring) C.jstring {
	cPath := C.jstringToC(env, jpath)
	p := ""
	if cPath != nil {
		p = C.GoString(cPath)
		C.releaseJString(env, jpath, cPath)
	}
	mime := contentTypeByName(p)
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = mime[:i]
	}
	cmime := C.CString(mime)
	defer C.free(unsafe.Pointer(cmime))
	return C.createJString(env, cmime)
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeEmitSystemEvent
func Java_com_malivvan_appkit_AppkitBridge_nativeEmitSystemEvent(env *C.JNIEnv, obj C.jobject, jname C.jstring, jjson C.jstring) {
	cName := C.jstringToC(env, jname)
	name := ""
	if cName != nil {
		name = C.GoString(cName)
		C.releaseJString(env, jname, cName)
	}
	cJSON := C.jstringToC(env, jjson)
	jsonStr := ""
	if cJSON != nil {
		jsonStr = C.GoString(cJSON)
		C.releaseJString(env, jjson, cJSON)
	}
	emitAppEvent(AppEventType(name), jsonStr)
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeEmitEvent
func Java_com_malivvan_appkit_AppkitBridge_nativeEmitEvent(env *C.JNIEnv, obj C.jobject, jname C.jstring, jjson C.jstring) {
	cName := C.jstringToC(env, jname)
	name := ""
	if cName != nil {
		name = C.GoString(cName)
		C.releaseJString(env, jname, cName)
	}
	cJSON := C.jstringToC(env, jjson)
	jsonStr := ""
	if cJSON != nil {
		jsonStr = C.GoString(cJSON)
		C.releaseJString(env, jjson, cJSON)
	}
	emitEventToJS(name, jsonStr)
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeDialogCallback
func Java_com_malivvan_appkit_AppkitBridge_nativeDialogCallback(env *C.JNIEnv, obj C.jobject, callbackID C.jint, buttonIndex C.jint) {
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeFilePickerResult
func Java_com_malivvan_appkit_AppkitBridge_nativeFilePickerResult(env *C.JNIEnv, obj C.jobject, callbackID C.jint, jpath C.jstring) {
	if cPath := C.jstringToC(env, jpath); cPath != nil {
		C.releaseJString(env, jpath, cPath)
	}
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeFilePickerDone
func Java_com_malivvan_appkit_AppkitBridge_nativeFilePickerDone(env *C.JNIEnv, obj C.jobject, callbackID C.jint) {
}

//export Java_com_malivvan_appkit_AppkitBridge_nativeMainThreadCallback
func Java_com_malivvan_appkit_AppkitBridge_nativeMainThreadCallback(env *C.JNIEnv, obj C.jobject, callbackID C.jint) {
}

//export Java_com_malivvan_appkit_AppkitAccessibilityService_nativeAccessibilityEvent
func Java_com_malivvan_appkit_AppkitAccessibilityService_nativeAccessibilityEvent(env *C.JNIEnv, obj C.jobject, jname C.jstring, jjson C.jstring) {
	cName := C.jstringToC(env, jname)
	name := ""
	if cName != nil {
		name = C.GoString(cName)
		C.releaseJString(env, jname, cName)
	}
	cJSON := C.jstringToC(env, jjson)
	jsonStr := ""
	if cJSON != nil {
		jsonStr = C.GoString(cJSON)
		C.releaseJString(env, jjson, cJSON)
	}
	emitAppEvent(AppEventType(name), jsonStr)
}

//export Java_com_malivvan_appkit_AppkitAccessibilityService_nativeAccessibilityState
func Java_com_malivvan_appkit_AppkitAccessibilityService_nativeAccessibilityState(env *C.JNIEnv, obj C.jobject, jconnected C.jboolean) {
	payload := "{\"connected\":false}"
	if jconnected != 0 {
		payload = "{\"connected\":true}"
	}
	emitAppEvent(EventAccessibilityState, payload)
}

//export Java_com_malivvan_appkit_AppkitServiceEvents_nativeServiceEvent
func Java_com_malivvan_appkit_AppkitServiceEvents_nativeServiceEvent(env *C.JNIEnv, obj C.jobject, jname C.jstring, jjson C.jstring) {
	cName := C.jstringToC(env, jname)
	name := ""
	if cName != nil {
		name = C.GoString(cName)
		C.releaseJString(env, jname, cName)
	}
	cJSON := C.jstringToC(env, jjson)
	jsonStr := ""
	if cJSON != nil {
		jsonStr = C.GoString(cJSON)
		C.releaseJString(env, jjson, cJSON)
	}
	emitAppEvent(AppEventType(name), jsonStr)
}

//export Java_com_malivvan_appkit_AppkitVpnService_nativeVpnEstablished
func Java_com_malivvan_appkit_AppkitVpnService_nativeVpnEstablished(env *C.JNIEnv, obj C.jobject, jfd C.jint) {
	storeAndroidVPNFd(int(jfd))
}

//export Java_com_malivvan_appkit_AppkitCallScreeningService_nativeScreenCall
func Java_com_malivvan_appkit_AppkitCallScreeningService_nativeScreenCall(env *C.JNIEnv, obj C.jobject, jjson C.jstring) C.jstring {
	cJSON := C.jstringToC(env, jjson)
	details := ""
	if cJSON != nil {
		details = C.GoString(cJSON)
		C.releaseJString(env, jjson, cJSON)
	}
	resp := androidScreenCallJSON(details)
	cResp := C.CString(resp)
	defer C.free(unsafe.Pointer(cResp))
	return C.createJString(env, cResp)
}
