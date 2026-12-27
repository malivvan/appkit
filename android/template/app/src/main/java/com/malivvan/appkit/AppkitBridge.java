package com.malivvan.appkit;

import android.app.Activity;
import android.app.AlarmManager;
import android.app.AppOpsManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.usage.UsageEvents;
import android.app.usage.UsageStats;
import android.app.usage.UsageStatsManager;
import android.app.admin.DevicePolicyManager;
import android.app.role.RoleManager;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.IntentFilter;
import android.content.res.Configuration;
import android.graphics.Rect;
import android.hardware.Sensor;
import android.hardware.SensorEvent;
import android.hardware.SensorEventListener;
import android.hardware.SensorManager;
import android.hardware.camera2.CameraCharacteristics;
import android.hardware.camera2.CameraManager;
import android.location.Location;
import android.location.LocationListener;
import android.location.LocationManager;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.Uri;
import android.net.VpnService;
import android.os.BatteryManager;
import android.os.Build;
import android.os.Bundle;
import android.os.Environment;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.os.StatFs;
import android.os.VibrationEffect;
import android.os.Vibrator;
import android.provider.Settings;
import android.speech.tts.TextToSpeech;
import android.util.DisplayMetrics;
import android.util.Log;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.WindowManager;
import android.webkit.WebView;
import android.widget.Toast;

import androidx.appcompat.app.AlertDialog;
import androidx.biometric.BiometricManager;
import androidx.biometric.BiometricPrompt;
import androidx.core.app.NotificationCompat;
import androidx.core.app.RemoteInput;
import androidx.core.content.ContextCompat;
import androidx.core.content.FileProvider;
import androidx.fragment.app.FragmentActivity;
import androidx.security.crypto.EncryptedSharedPreferences;
import androidx.security.crypto.MasterKey;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Locale;
import java.util.concurrent.Executor;

/**
 * AppkitBridge manages the connection between the Java/Android side and the Go
 * native library. It handles:
 * - Loading and initializing the native Go library
 * - Serving asset requests from Go
 * - Passing messages between JavaScript and Go
 * - Native facilities the Go side calls via JNI (dialogs, clipboard,
 *   screen/device info, toasts, vibration, main-thread dispatch)
 */
public class AppkitBridge {
    private static final String TAG = "AppkitBridge";
    private static final boolean DEBUG = BuildConfig.DEBUG;
    private static final int LOCATION_PERMISSION_REQUEST = 1002;

    static {
        // Load the native Go library
        System.loadLibrary("appkit");
    }

    private static final String ASSET_ORIGIN = "https://appkit.localhost";

    // Notification action/reply extras shared with AppkitNotificationReceiver.
    public static final String EXTRA_NOTIF_ID = "appkit.notif.id";
    public static final String EXTRA_NOTIF_ACTION = "appkit.notif.action";
    public static final String ACTION_NOTIFICATION_ACTION = "com.malivvan.appkit.NOTIF_ACTION";
    public static final String REPLY_KEY = "appkit.reply";

    // Background scheduling extras shared with AppkitAlarmReceiver.
    public static final String ACTION_SCHEDULE = "com.malivvan.appkit.SCHEDULE";
    public static final String EXTRA_SCHEDULE_ID = "appkit.schedule.id";
    public static final String EXTRA_SCHEDULE_PAYLOAD = "appkit.schedule.payload";

    // The live bridge instance so the broadcast receiver (same process) can
    // emit notification-action events without an Activity reference.
    private static volatile AppkitBridge instance;
    private static volatile String pendingNotificationEvent;
    private static volatile String pendingPushEvent;
    private static volatile String pendingScheduleEvent;
    private volatile boolean pageLoaded = false;
    private String pendingNewIntent = null;

    private final Activity activity;
    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private WebView webView;
    private volatile String currentUrl = "";
    private volatile boolean goRequestedURL = false;
    private volatile boolean initialized = false;
    private SharedPreferences cachedSecurePrefs;
    private boolean securePrefsResolved = false;

    // Phase D state: sensor listeners, speech engine and keyboard watcher are
    // retained so they can be registered and torn down on demand.
    private SensorEventListener accelListener;
    private SensorEventListener proximityListener;
    private long lastMotionEmit = 0;
    private TextToSpeech tts;
    private View.OnApplyWindowInsetsListener keyboardListener;
    // Battery: remember the user's intent so sensors paused while the app is
    // backgrounded can be restored on foreground; the torch is switched off.
    private boolean motionWanted = false;
    private boolean proximityWanted = false;
    private boolean torchOn = false;
    private boolean pendingLocationRequest = false;
    private static final int GENERIC_PERMISSION_REQUEST = 1100;
    private String pendingPermissionKey = null;

    // Native methods - implemented in Go
    private static native void nativeInit(AppkitBridge bridge);
    private static native void nativeShutdown();
    private static native void nativeOnStart();
    private static native void nativeOnResume();
    private static native void nativeOnPause();
    private static native void nativeOnStop();
    private static native void nativeOnLowMemory();
    private static native void nativeOnPageFinished(String url);
    private static native String nativeGetRuntimeScript();
    private static native byte[] nativeServeAsset(String path, String method, String headers);
    private static native String nativeHandleMessage(String message);
    private static native String nativeHandleRuntimeCall(String payload);
    private static native String nativeGetAssetMimeType(String path);
    private static native void nativeDialogCallback(int callbackID, int buttonIndex);
    private static native void nativeFilePickerResult(int callbackID, String path);
    private static native void nativeFilePickerDone(int callbackID);
    private static native void nativeMainThreadCallback(int callbackID);
    private static native void nativeEmitSystemEvent(String name, String json);
    private static native void nativeEmitEvent(String name, String json);
    private static native String nativeGetCSP();
    private static native int nativeHandleNavigation(String url);
    private static native boolean nativeIsStrict();

    public AppkitBridge(Activity activity) {
        this.activity = activity;
    }

    /**
     * Initialize the native Go library
     */
    public void initialize() {
        if (initialized) {
            return;
        }
        try {
            nativeInit(this);
            initialized = true;
            instance = this;
            Log.i(TAG, "Appkit bridge initialized");
        } catch (Exception e) {
            Log.e(TAG, "Failed to initialize Appkit bridge", e);
        }
    }

    /**
     * Shutdown the native Go library
     */
    public void shutdown() {
        if (!initialized) {
            return;
        }
        try {
            nativeShutdown();
            initialized = false;
        } catch (Exception e) {
            Log.e(TAG, "Error during shutdown", e);
        }
    }

    /**
     * The WebView used for JavaScript execution. Must be set before the page
     * loads.
     */
    public void setWebView(WebView webView) {
        this.webView = webView;
    }

    // Lifecycle forwarding

    public void onStart() {
        if (initialized) nativeOnStart();
        resumeFeaturesForForeground();
    }

    public void onResume() {
        if (initialized) nativeOnResume();
        emitExactAlarmState();
        emitCallScreeningRole();
    }

    public void onPause() {
        if (initialized) nativeOnPause();
    }

    public void onStop() {
        if (initialized) nativeOnStop();
        pauseFeaturesForBackground();
    }

    public void onLowMemory() {
        if (initialized) nativeOnLowMemory();
    }

    /**
     * The runtime core script (window._appkit etc.) to inject at
     * document start. Returns null if it is not available.
     */
    public String getRuntimeScript() {
        if (!initialized) return null;
        try {
            return nativeGetRuntimeScript();
        } catch (Throwable e) {
            Log.e(TAG, "getRuntimeScript failed", e);
            return null;
        }
    }

    /**
     * Notify Go that the page finished loading.
     */
    public void onPageFinished(String url) {
        setCurrentUrl(url);
        pageLoaded = true;
        if (initialized) nativeOnPageFinished(url);
        flushPendingEvents();
    }

    /**
     * Flush events that arrived before the page was ready (cold-start deep
     * links and notification actions).
     */
    private void flushPendingEvents() {
        if (!initialized || !pageLoaded) return;
        if (pendingNewIntent != null) {
            String p = pendingNewIntent;
            pendingNewIntent = null;
            emitEvent("app:newIntent", p);
        }
        String pn = pendingNotificationEvent;
        if (pn != null) {
            pendingNotificationEvent = null;
            emitEvent("common:notificationAction", pn);
        }
        String pp = pendingPushEvent;
        if (pp != null) {
            pendingPushEvent = null;
            emitEvent("common:push", pp);
        }
        String ps = pendingScheduleEvent;
        if (ps != null) {
            pendingScheduleEvent = null;
            emitEvent("common:schedule", ps);
        }
    }

    /**
     * Record the current top-level document URL for origin gating of the JS
     * bridge.
     */
    public void setCurrentUrl(String url) {
        this.currentUrl = url != null ? url : "";
    }

    /**
     * Report whether the current top-level document is the app's own content
     * origin. In strict mode the Java bridge rejects calls from any other
     * document/frame origin.
     */
    public boolean isOriginAllowed() {
        if (!isStrict()) return true;
        String u = currentUrl;
        return u != null && (u.startsWith(ASSET_ORIGIN + "/") || u.equals(ASSET_ORIGIN));
    }

    public boolean isStrict() {
        if (!initialized) return false;
        try {
            return nativeIsStrict();
        } catch (Throwable e) {
            return false;
        }
    }

    /**
     * Content-Security-Policy configured for the current view (empty when
     * disabled).
     */
    public String getCSP() {
        if (!initialized) return "";
        try {
            String csp = nativeGetCSP();
            return csp != null ? csp : "";
        } catch (Throwable e) {
            Log.e(TAG, "getCSP failed", e);
            return "";
        }
    }

    /**
     * Decide a navigation request: 0 allow in place, 1 block (opened
     * externally or ignored), 2 block and detach the JS bridge.
     */
    public int handleNavigation(String url) {
        if (!initialized || url == null) return 0;
        try {
            return nativeHandleNavigation(url);
        } catch (Throwable e) {
            Log.e(TAG, "handleNavigation failed", e);
            return 0;
        }
    }

    /**
     * Installed Android System WebView package version (empty when unknown).
     */
    public String getWebViewVersion() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            try {
                PackageInfo info = WebView.getCurrentWebViewPackage();
                if (info != null && info.versionName != null) {
                    return info.versionName;
                }
            } catch (Throwable e) {
                Log.e(TAG, "getWebViewVersion failed", e);
            }
        }
        return "";
    }

    /**
     * Emit a "system:*" event (battery, network, lock, theme, lifecycle) to JS.
     * Called from the system-event receivers registered by MainActivity.
     */
    public void emitSystemEvent(String name, String json) {
        if (initialized) nativeEmitSystemEvent(name, json);
    }

    /**
     * Emit an arbitrary custom event with a JSON payload to JS. Used by the
     * mobile-feature bridges to deliver asynchronous results.
     */
    public void emitEvent(String name, String json) {
        if (initialized) nativeEmitEvent(name, json);
    }

    /**
     * Emit a notification-action event from {@link AppkitNotificationReceiver}.
     * The bridge instance is reached statically; if the process was
     * cold-started or the page is not loaded yet, the event is buffered until
     * the page finishes loading.
     */
    public static void emitNotificationEvent(String json) {
        AppkitBridge b = instance;
        if (b != null && b.initialized && b.pageLoaded) {
            b.emitEvent("common:notificationAction", json);
        } else {
            pendingNotificationEvent = json;
        }
    }

    /**
     * Emit a push event from {@link AppkitPushService} (token refresh or an
     * incoming message). Buffered until the page is ready when necessary.
     */
    public static void emitPushEvent(String json) {
        AppkitBridge b = instance;
        if (b != null && b.initialized && b.pageLoaded) {
            b.emitEvent("common:push", json);
        } else {
            pendingPushEvent = json;
        }
    }

    /**
     * Emit a scheduled-alarm event from {@link AppkitAlarmReceiver}. Buffered
     * until the page is ready when necessary.
     */
    public static void emitScheduleEvent(String json) {
        AppkitBridge b = instance;
        if (b != null && b.initialized && b.pageLoaded) {
            b.emitEvent("common:schedule", json);
        } else {
            pendingScheduleEvent = json;
        }
    }

    /**
     * Cached FCM registration token (empty when the push module is disabled or
     * no token has arrived yet). Backs Android.PushToken().
     */
    public String getPushToken() {
        try {
            SharedPreferences p = activity.getSharedPreferences("appkit_push", Context.MODE_PRIVATE);
            String t = p.getString("token", "");
            return t != null ? t : "";
        } catch (Exception e) {
            return "";
        }
    }

    /**
     * Route a launch/new intent (notification tap, deep link) to Go/JS as an
     * "app:newIntent" event. Called from onCreate (cold start) and onNewIntent.
     */
    public void handleNewIntent(Intent intent) {
        String json = launchIntentJson(intent);
        if (json == null) return;
        if (initialized && pageLoaded) {
            emitEvent("app:newIntent", json);
        } else {
            pendingNewIntent = json;
        }
    }

    /**
     * Build a JSON description of an intent's data/extras, or null when the
     * intent carries nothing meaningful (e.g. the plain launcher intent).
     */
    private String launchIntentJson(Intent intent) {
        if (intent == null) return null;
        try {
            Uri data = intent.getData();
            Bundle extras = intent.getExtras();
            boolean meaningful = data != null || (extras != null && !extras.isEmpty());
            if (!meaningful) return null;
            JSONObject o = new JSONObject();
            if (data != null) o.put("url", data.toString());
            String action = intent.getAction();
            if (action != null) o.put("action", action);
            if (extras != null) {
                JSONObject ex = new JSONObject();
                for (String key : extras.keySet()) {
                    Object val = extras.get(key);
                    if (val != null) ex.put(key, String.valueOf(val));
                }
                if (ex.length() > 0) o.put("extras", ex);
            }
            return o.toString();
        } catch (Exception e) {
            Log.e(TAG, "launchIntentJson failed", e);
            return null;
        }
    }

    /**
     * Serve an asset from the Go asset server
     */
    public byte[] serveAsset(String path, String method, String headers) {
        if (!initialized) {
            Log.w(TAG, "Bridge not initialized, cannot serve asset: " + path);
            return null;
        }
        if (DEBUG) Log.d(TAG, "Serving asset: " + path);
        try {
            return nativeServeAsset(path, method, headers);
        } catch (Exception e) {
            Log.e(TAG, "Error serving asset: " + path, e);
            return null;
        }
    }

    /**
     * Get the MIME type for an asset
     */
    public String getAssetMimeType(String path) {
        if (!initialized) {
            return "application/octet-stream";
        }
        try {
            String mimeType = nativeGetAssetMimeType(path);
            return mimeType != null ? mimeType : "application/octet-stream";
        } catch (Exception e) {
            return "application/octet-stream";
        }
    }

    /**
     * Handle a message from JavaScript
     */
    public String handleMessage(String message) {
        if (!initialized) {
            Log.w(TAG, "Bridge not initialized, cannot handle message");
            return "{\"error\":\"Bridge not initialized\"}";
        }
        if (DEBUG) Log.d(TAG, "Message from JS: " + message);
        try {
            return nativeHandleMessage(message);
        } catch (Exception e) {
            Log.e(TAG, "Error handling message", e);
            return "{\"error\":\"" + e.getMessage() + "\"}";
        }
    }

    /**
     * Handle a runtime call from JavaScript (the Android transport).
     * The payload and response are JSON strings.
     */
    public String handleRuntimeCall(String payload) {
        if (!initialized) {
            return "{\"ok\":false,\"error\":\"Bridge not initialized\"}";
        }
        if (DEBUG) Log.d(TAG, "Runtime call: " + payload);
        try {
            return nativeHandleRuntimeCall(payload);
        } catch (Exception e) {
            Log.e(TAG, "Error in runtime call", e);
            return "{\"ok\":false,\"error\":\"" + e.getMessage() + "\"}";
        }
    }

    /**
     * Load a URL in the WebView. Called from Go via JNI (any thread). Marks that
     * Go requested the initial URL so loadApplication() does not also load the
     * default page.
     */
    public void loadURL(final String url) {
        goRequestedURL = true;
        mainHandler.post(() -> {
            WebView view = webView;
            if (view != null) view.loadUrl(url);
        });
    }

    /**
     * Returns true if Go already requested a URL to load, clearing the flag.
     */
    public boolean consumeGoRequestedURL() {
        boolean v = goRequestedURL;
        goRequestedURL = false;
        return v;
    }

    /**
     * Execute JavaScript in the WebView. Called from Go via JNI (any thread).
     */
    public void executeJavaScript(final String js) {
        final WebView view = webView;
        if (view == null) {
            Log.w(TAG, "executeJavaScript: no WebView attached");
            return;
        }
        mainHandler.post(() -> view.evaluateJavascript(js, null));
    }

    // Facilities called from Go via JNI

    /**
     * Screen metrics as JSON: hardware pixels, density and system bar insets.
     */
    public String getScreenInfoJson() {
        try {
            JSONObject result = new JSONObject();

            int insetTop = 0, insetBottom = 0, insetLeft = 0, insetRight = 0;
            int widthPx, heightPx;
            float density;

            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                android.view.WindowMetrics wm = activity.getWindowManager().getCurrentWindowMetrics();
                Rect bounds = wm.getBounds();
                widthPx = bounds.width();
                heightPx = bounds.height();
                density = activity.getResources().getDisplayMetrics().density;
                android.graphics.Insets insets = wm.getWindowInsets()
                        .getInsetsIgnoringVisibility(WindowInsets.Type.systemBars());
                insetTop = insets.top;
                insetBottom = insets.bottom;
                insetLeft = insets.left;
                insetRight = insets.right;
            } else {
                DisplayMetrics metrics = new DisplayMetrics();
                activity.getWindowManager().getDefaultDisplay().getRealMetrics(metrics);
                widthPx = metrics.widthPixels;
                heightPx = metrics.heightPixels;
                density = metrics.density;
            }

            result.put("widthPx", widthPx);
            result.put("heightPx", heightPx);
            result.put("density", density);
            result.put("insetTop", insetTop);
            result.put("insetBottom", insetBottom);
            result.put("insetLeft", insetLeft);
            result.put("insetRight", insetRight);
            return result.toString();
        } catch (Exception e) {
            Log.e(TAG, "getScreenInfoJson failed", e);
            return "";
        }
    }

    /**
     * Device information as JSON.
     */
    public String getDeviceInfoJson() {
        try {
            JSONObject result = new JSONObject();
            result.put("manufacturer", Build.MANUFACTURER);
            result.put("brand", Build.BRAND);
            result.put("model", Build.MODEL);
            result.put("device", Build.DEVICE);
            result.put("version", Build.VERSION.RELEASE);
            result.put("sdkInt", Build.VERSION.SDK_INT);
            return result.toString();
        } catch (Exception e) {
            return "";
        }
    }

    public boolean isDarkMode() {
        int mode = activity.getResources().getConfiguration().uiMode
                & Configuration.UI_MODE_NIGHT_MASK;
        return mode == Configuration.UI_MODE_NIGHT_YES;
    }

    public boolean isMainThread() {
        return Looper.myLooper() == Looper.getMainLooper();
    }

    /**
     * Post a Go callback onto the Android main thread.
     */
    public void runOnMainThread(final int callbackID) {
        // Guard against the callback firing after shutdown() tore down the Go side
        mainHandler.post(() -> {
            if (initialized) nativeMainThreadCallback(callbackID);
        });
    }

    // Clipboard (note: reads on Android 10+ require input focus)

    public void setClipboardText(String text) {
        try {
            ClipboardManager cm = (ClipboardManager) activity.getSystemService(Context.CLIPBOARD_SERVICE);
            cm.setPrimaryClip(ClipData.newPlainText("appkit", text));
        } catch (Exception e) {
            Log.e(TAG, "setClipboardText failed", e);
        }
    }

    public String getClipboardText() {
        try {
            ClipboardManager cm = (ClipboardManager) activity.getSystemService(Context.CLIPBOARD_SERVICE);
            ClipData clip = cm.getPrimaryClip();
            if (clip != null && clip.getItemCount() > 0) {
                CharSequence text = clip.getItemAt(0).coerceToText(activity);
                return text != null ? text.toString() : "";
            }
        } catch (Exception e) {
            Log.e(TAG, "getClipboardText failed", e);
        }
        return "";
    }

    public void showToast(final String message) {
        mainHandler.post(() -> Toast.makeText(activity, message, Toast.LENGTH_SHORT).show());
    }

    public void vibrate(int durationMs) {
        try {
            Vibrator vibrator = (Vibrator) activity.getSystemService(Context.VIBRATOR_SERVICE);
            if (vibrator == null || !vibrator.hasVibrator()) {
                return;
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                vibrator.vibrate(VibrationEffect.createOneShot(durationMs, VibrationEffect.DEFAULT_AMPLITUDE));
            } else {
                vibrator.vibrate(durationMs);
            }
        } catch (Exception e) {
            Log.e(TAG, "vibrate failed", e);
        }
    }

    // MARK: - Mobile features (Phase A)

    /**
     * Present the Android share chooser. json: {"text": "...", "url": "..."}.
     */
    public void share(final String json) {
        mainHandler.post(() -> {
            try {
                JSONObject opts = new JSONObject(json);
                String text = opts.optString("text", "");
                String url = opts.optString("url", "");
                StringBuilder body = new StringBuilder();
                if (!text.isEmpty()) body.append(text);
                if (!url.isEmpty()) {
                    if (body.length() > 0) body.append("\n");
                    body.append(url);
                }
                if (body.length() == 0) return;
                Intent send = new Intent(Intent.ACTION_SEND);
                send.setType("text/plain");
                send.putExtra(Intent.EXTRA_TEXT, body.toString());
                Intent chooser = Intent.createChooser(send, null);
                chooser.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(chooser);
            } catch (Exception e) {
                Log.e(TAG, "share failed", e);
            }
        });
    }

    /**
     * Open a URL in the system browser.
     */
    public void openURL(final String url) {
        mainHandler.post(() -> {
            try {
                Intent view = new Intent(Intent.ACTION_VIEW, Uri.parse(url));
                view.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(view);
            } catch (Exception e) {
                Log.e(TAG, "openURL failed", e);
            }
        });
    }

    /**
     * Keep the screen on (1) or release the hold (0) via FLAG_KEEP_SCREEN_ON.
     */
    public void setKeepAwake(final int enabled) {
        mainHandler.post(() -> {
            if (enabled != 0) {
                activity.getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
            } else {
                activity.getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
            }
        });
    }

    /**
     * Toggle the camera flash (torch). Emits "common:torch" with the resulting
     * state and availability.
     */
    public void setTorch(final int enabled) {
        mainHandler.post(() -> {
            try {
                CameraManager cm = (CameraManager) activity.getSystemService(Context.CAMERA_SERVICE);
                String flashId = null;
                for (String id : cm.getCameraIdList()) {
                    Boolean hasFlash = cm.getCameraCharacteristics(id)
                            .get(CameraCharacteristics.FLASH_INFO_AVAILABLE);
                    if (Boolean.TRUE.equals(hasFlash)) {
                        flashId = id;
                        break;
                    }
                }
                if (flashId == null) {
                    emitEvent("common:torch", "{\"on\":false,\"available\":false}");
                    return;
                }
                cm.setTorchMode(flashId, enabled != 0);
                torchOn = enabled != 0;
                emitEvent("common:torch",
                        enabled != 0 ? "{\"on\":true,\"available\":true}"
                                     : "{\"on\":false,\"available\":true}");
            } catch (Exception e) {
                Log.e(TAG, "setTorch failed", e);
                emitEvent("common:torch", "{\"on\":false,\"available\":false}");
            }
        });
    }

    // MARK: - Mobile features (Phase B)

    /**
     * System-bar insets as JSON {"top","bottom","left","right"} in px.
     */
    public String getSafeAreaJson() {
        try {
            int top = 0, bottom = 0, left = 0, right = 0;
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                android.graphics.Insets insets = activity.getWindowManager()
                        .getCurrentWindowMetrics().getWindowInsets()
                        .getInsetsIgnoringVisibility(WindowInsets.Type.systemBars());
                top = insets.top; bottom = insets.bottom; left = insets.left; right = insets.right;
            }
            return new JSONObject()
                    .put("top", top).put("bottom", bottom)
                    .put("left", left).put("right", right).toString();
        } catch (Exception e) {
            return "{\"top\":0,\"bottom\":0,\"left\":0,\"right\":0}";
        }
    }

    /**
     * Set window brightness, 0-100. A negative value restores the system default.
     */
    public void setBrightness(final int pct) {
        mainHandler.post(() -> {
            try {
                WindowManager.LayoutParams lp = activity.getWindow().getAttributes();
                lp.screenBrightness = pct < 0 ? WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE
                                              : Math.max(0.01f, Math.min(1f, pct / 100f));
                activity.getWindow().setAttributes(lp);
            } catch (Exception e) {
                Log.e(TAG, "setBrightness failed", e);
            }
        });
    }

    /**
     * Current brightness as {"value": 0.0-1.0}. Falls back to the system
     * brightness setting when the window has not overridden it.
     */
    public String getBrightnessJson() {
        try {
            float v = activity.getWindow().getAttributes().screenBrightness;
            if (v < 0) {
                int sys = Settings.System.getInt(activity.getContentResolver(),
                        Settings.System.SCREEN_BRIGHTNESS, 128);
                v = sys / 255f;
            }
            return new JSONObject().put("value", v).toString();
        } catch (Exception e) {
            return "{\"value\":-1}";
        }
    }

    /**
     * App info as JSON {"name","version","build","bundleId"}.
     */
    public String getAppInfoJson() {
        try {
            PackageInfo pi = activity.getPackageManager()
                    .getPackageInfo(activity.getPackageName(), 0);
            long code = Build.VERSION.SDK_INT >= Build.VERSION_CODES.P
                    ? pi.getLongVersionCode()
                    : pi.versionCode;
            CharSequence label = activity.getApplicationInfo()
                    .loadLabel(activity.getPackageManager());
            return new JSONObject()
                    .put("name", label != null ? label.toString() : "")
                    .put("version", pi.versionName != null ? pi.versionName : "")
                    .put("build", String.valueOf(code))
                    .put("bundleId", activity.getPackageName())
                    .toString();
        } catch (Exception e) {
            return "{}";
        }
    }

    /**
     * Lock orientation to "portrait", "landscape" or "auto".
     */
    public void setOrientation(final String mode) {
        mainHandler.post(() -> {
            int o = ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED;
            if ("portrait".equals(mode)) o = ActivityInfo.SCREEN_ORIENTATION_PORTRAIT;
            else if ("landscape".equals(mode)) o = ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE;
            activity.setRequestedOrientation(o);
        });
    }

    /**
     * Current orientation as {"orientation":"portrait"|"landscape"}.
     */
    public String getOrientationJson() {
        int o = activity.getResources().getConfiguration().orientation;
        String s = o == Configuration.ORIENTATION_LANDSCAPE ? "landscape" : "portrait";
        try {
            return new JSONObject().put("orientation", s).toString();
        } catch (Exception e) {
            return "{\"orientation\":\"" + s + "\"}";
        }
    }

    /**
     * Set status-bar appearance. json: {"style":"light|dark|default","hidden":bool}.
     * "light" = light (white) icons; "dark" = dark icons.
     */
    public void setStatusBar(final String json) {
        mainHandler.post(() -> {
            try {
                JSONObject opts = new JSONObject(json);
                String style = opts.optString("style", "default");
                boolean hidden = opts.optBoolean("hidden", false);

                String color = opts.has("color") ? opts.optString("color") : null;

                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    WindowInsetsController c = activity.getWindow().getInsetsController();
                    if (c != null) {
                        if ("dark".equals(style)) {
                            c.setSystemBarsAppearance(
                                    WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS,
                                    WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS);
                        } else if ("light".equals(style)) {
                            c.setSystemBarsAppearance(0,
                                    WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS);
                        }
                        if (hidden) c.hide(WindowInsets.Type.statusBars());
                        else c.show(WindowInsets.Type.statusBars());
                    }
                } else {
                    int vis = activity.getWindow().getDecorView().getSystemUiVisibility();
                    if ("dark".equals(style)) vis |= View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR;
                    else if ("light".equals(style)) vis &= ~View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR;
                    if (hidden) vis |= View.SYSTEM_UI_FLAG_FULLSCREEN;
                    else vis &= ~View.SYSTEM_UI_FLAG_FULLSCREEN;
                    activity.getWindow().getDecorView().setSystemUiVisibility(vis);
                }

                // appicon color
                if (color != null && !color.isEmpty()) {
                    try {
                        activity.getWindow().setStatusBarColor(android.graphics.Color.parseColor(color));
                    } catch (IllegalArgumentException e) {
                        Log.e(TAG, "setStatusBar: invalid color \"" + color + "\"", e);
                    }
                }
            } catch (Exception e) {
                Log.e(TAG, "setStatusBar failed", e);
            }
        });
    }

    // MARK: - Mobile features (Phase C)

    private void emitBiometric(boolean ok, String error) {
        try {
            JSONObject o = new JSONObject().put("ok", ok);
            if (error != null) o.put("error", error);
            emitEvent("common:biometric", o.toString());
        } catch (Exception ignored) {
        }
    }

    /**
     * Show the BiometricPrompt (biometric or device credential). The outcome is
     * emitted as "common:biometric" {ok, error}.
     */
    public void authenticate(final String reason) {
        mainHandler.post(() -> {
            try {
                int allowed = BiometricManager.Authenticators.BIOMETRIC_WEAK
                        | BiometricManager.Authenticators.DEVICE_CREDENTIAL;
                BiometricManager bm = BiometricManager.from(activity);
                if (bm.canAuthenticate(allowed) != BiometricManager.BIOMETRIC_SUCCESS) {
                    emitBiometric(false, "no biometrics or device credential enrolled");
                    return;
                }
                Executor exec = ContextCompat.getMainExecutor(activity);
                BiometricPrompt prompt = new BiometricPrompt((FragmentActivity) activity, exec,
                        new BiometricPrompt.AuthenticationCallback() {
                            @Override
                            public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult result) {
                                emitBiometric(true, null);
                            }
                            @Override
                            public void onAuthenticationError(int code, CharSequence err) {
                                emitBiometric(false, err != null ? err.toString() : "error " + code);
                            }
                            // onAuthenticationFailed = a single non-match; prompt stays up, no terminal event.
                        });
                BiometricPrompt.PromptInfo info = new BiometricPrompt.PromptInfo.Builder()
                        .setTitle("Authenticate")
                        .setSubtitle(reason != null && !reason.isEmpty() ? reason : "Confirm it's you")
                        .setAllowedAuthenticators(allowed)
                        .build();
                prompt.authenticate(info);
            } catch (Exception e) {
                Log.e(TAG, "authenticate failed", e);
                emitBiometric(false, "exception");
            }
        });
    }

    /**
     * Post a local notification. Rich JSON fields (all optional):
     * {"title","body","id","channel","channelName","importance":"low|default|high",
     *  "group","groupSummary","ongoing","autoCancel","silent","color":"#RRGGBB",
     *  "actions":[{"title","action"}],"reply":bool,"replyLabel"}. Requests the
     * POST_NOTIFICATIONS runtime permission on Android 13+. Action taps and
     * inline replies arrive as the "common:notificationAction" event.
     */
    public void postNotification(final String json) {
        mainHandler.post(() -> {
            try {
                JSONObject opts = new JSONObject(json);
                String title = opts.optString("title", "Notification");
                String body = opts.optString("body", "");
                String channelId = opts.optString("channel", "appkit_default");
                String channelName = opts.optString("channelName", "General");
                int importance = NotificationManager.IMPORTANCE_DEFAULT;
                String imp = opts.optString("importance", "default");
                if ("low".equals(imp)) importance = NotificationManager.IMPORTANCE_LOW;
                else if ("high".equals(imp)) importance = NotificationManager.IMPORTANCE_HIGH;
                if ("high".equals(opts.optString("priority", ""))) {
                    importance = NotificationManager.IMPORTANCE_HIGH;
                }
                NotificationManager nm =
                        (NotificationManager) activity.getSystemService(Context.NOTIFICATION_SERVICE);
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    NotificationChannel ch = new NotificationChannel(channelId, channelName, importance);
                    nm.createNotificationChannel(ch);
                }
                if (Build.VERSION.SDK_INT >= 33 && activity.checkSelfPermission(
                        "android.permission.POST_NOTIFICATIONS") != PackageManager.PERMISSION_GRANTED) {
                    activity.requestPermissions(
                            new String[]{"android.permission.POST_NOTIFICATIONS"}, 1001);
                }
                int id = opts.has("id") ? opts.optInt("id")
                        : (int) (System.currentTimeMillis() & 0x0fffffff);
                boolean autoCancel = opts.optBoolean("autoCancel", true);
                boolean ongoing = opts.optBoolean("ongoing", false);
                boolean silent = opts.optBoolean("silent", false);
                String group = opts.optString("group", "");
                boolean groupSummary = opts.optBoolean("groupSummary", false);

                NotificationCompat.Builder b = new NotificationCompat.Builder(activity, channelId)
                        .setSmallIcon(android.R.drawable.ic_dialog_info)
                        .setContentTitle(title)
                        .setContentText(body)
                        .setAutoCancel(autoCancel)
                        .setOngoing(ongoing);
                if (silent) {
                    b.setSilent(true);
                }
                if (!group.isEmpty()) {
                    b.setGroup(group);
                    if (groupSummary) b.setGroupSummary(true);
                }
                if (opts.has("color")) {
                    try {
                        b.setColor(android.graphics.Color.parseColor(opts.optString("color")));
                    } catch (Exception ignored) {
                    }
                }
                Intent launch = activity.getPackageManager()
                        .getLaunchIntentForPackage(activity.getPackageName());
                if (launch != null) {
                    b.setContentIntent(PendingIntent.getActivity(
                            activity, id, launch, pendingFlags(false)));
                }
                String category = opts.optString("category", "");
                if (!category.isEmpty()) {
                    b.setCategory(category);
                }
                if (opts.optBoolean("fullScreenIntent", false)) {
                    Intent fsLaunch = launch != null
                            ? new Intent(launch)
                            : new Intent(activity, MainActivity.class);
                    fsLaunch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK
                            | Intent.FLAG_ACTIVITY_SINGLE_TOP);
                    PendingIntent fsPi = PendingIntent.getActivity(
                            activity, id * 17 + 1, fsLaunch, pendingFlags(false));
                    boolean canUse = true;
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                        canUse = nm != null && nm.canUseFullScreenIntent();
                    }
                    if (canUse) {
                        b.setFullScreenIntent(fsPi, true);
                        if (category.isEmpty()) {
                            b.setCategory(NotificationCompat.CATEGORY_CALL);
                        }
                    }
                }
                JSONArray actions = opts.optJSONArray("actions");
                if (actions != null) {
                    for (int i = 0; i < actions.length(); i++) {
                        JSONObject a = actions.optJSONObject(i);
                        if (a == null) continue;
                        String aTitle = a.optString("title", "Action");
                        String aAction = a.optString("action", "action" + i);
                        Intent ai = new Intent(activity, AppkitNotificationReceiver.class)
                                .setAction(ACTION_NOTIFICATION_ACTION)
                                .putExtra(EXTRA_NOTIF_ID, id)
                                .putExtra(EXTRA_NOTIF_ACTION, aAction);
                        PendingIntent pi = PendingIntent.getBroadcast(
                                activity, id * 31 + i, ai, pendingFlags(false));
                        b.addAction(0, aTitle, pi);
                    }
                }
                if (opts.optBoolean("reply", false)) {
                    String replyLabel = opts.optString("replyLabel", "Reply");
                    RemoteInput remote = new RemoteInput.Builder(REPLY_KEY)
                            .setLabel(replyLabel).build();
                    Intent ri = new Intent(activity, AppkitNotificationReceiver.class)
                            .setAction(ACTION_NOTIFICATION_ACTION)
                            .putExtra(EXTRA_NOTIF_ID, id)
                            .putExtra(EXTRA_NOTIF_ACTION, "reply");
                    PendingIntent replyPi = PendingIntent.getBroadcast(
                            activity, id, ri, pendingFlags(true));
                    NotificationCompat.Action replyAction = new NotificationCompat.Action.Builder(
                            0, replyLabel, replyPi).addRemoteInput(remote).build();
                    b.addAction(replyAction);
                }
                nm.notify(id, b.build());
                emitEvent("common:notification", "{\"ok\":true,\"id\":" + id + "}");
            } catch (Exception e) {
                Log.e(TAG, "postNotification failed", e);
                emitEvent("common:notification", "{\"ok\":false}");
            }
        });
    }

    /**
     * PendingIntent flags: immutable for ordinary actions, mutable only where
     * the system must attach RemoteInput results (API 31+). On API 23-30 a
     * mutable PendingIntent is the default, so no flag is set.
     */
    private static int pendingFlags(boolean mutable) {
        int flags = PendingIntent.FLAG_UPDATE_CURRENT;
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            flags |= mutable ? PendingIntent.FLAG_MUTABLE : PendingIntent.FLAG_IMMUTABLE;
        } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M && !mutable) {
            flags |= PendingIntent.FLAG_IMMUTABLE;
        }
        return flags;
    }

    /** Dismiss the notification with the given id. */
    public void cancelNotification(final int id) {
        mainHandler.post(() -> {
            try {
                NotificationManager nm =
                        (NotificationManager) activity.getSystemService(Context.NOTIFICATION_SERVICE);
                nm.cancel(id);
            } catch (Exception e) {
                Log.e(TAG, "cancelNotification failed", e);
            }
        });
    }

    /** Dismiss every notification posted by the app. */
    public void cancelAllNotifications() {
        mainHandler.post(() -> {
            try {
                NotificationManager nm =
                        (NotificationManager) activity.getSystemService(Context.NOTIFICATION_SERVICE);
                nm.cancelAll();
            } catch (Exception e) {
                Log.e(TAG, "cancelAllNotifications failed", e);
            }
        });
    }

    /**
     * Arm a one-shot background alarm that delivers its payload as the
     * "common:schedule" event. json: {"id":int,"triggerAtMs":epochMillis,"payload":"..."}.
     * Uses exact alarms when permitted (Android 12+ SCHEDULE_EXACT_ALARM),
     * otherwise inexact-and-idle.
     */
    public void schedule(final String json) {
        mainHandler.post(() -> {
            try {
                JSONObject o = new JSONObject(json);
                int id = o.optInt("id", 0);
                long triggerAt = o.optLong("triggerAtMs",
                        System.currentTimeMillis() + 60_000L);
                String payload = o.optString("payload", "{}");
                Intent intent = new Intent(activity, AppkitAlarmReceiver.class)
                        .setAction(ACTION_SCHEDULE)
                        .putExtra(EXTRA_SCHEDULE_ID, id)
                        .putExtra(EXTRA_SCHEDULE_PAYLOAD, payload);
                PendingIntent pi = PendingIntent.getBroadcast(
                        activity, id, intent, pendingFlags(false));
                AlarmManager am = (AlarmManager) activity.getSystemService(Context.ALARM_SERVICE);
                if (am != null) {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                        if (am.canScheduleExactAlarms()) {
                            am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, triggerAt, pi);
                        } else {
                            am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, triggerAt, pi);
                        }
                    } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
                        am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, triggerAt, pi);
                    } else {
                        am.setExact(AlarmManager.RTC_WAKEUP, triggerAt, pi);
                    }
                }
                emitEvent("common:schedule", "{\"ok\":true,\"id\":" + id + "}");
            } catch (Exception e) {
                Log.e(TAG, "schedule failed", e);
                emitEvent("common:schedule", "{\"ok\":false}");
            }
        });
    }

    /** Disarm a previously scheduled alarm by id. */
    public void cancelSchedule(final int id) {
        mainHandler.post(() -> {
            try {
                Intent intent = new Intent(activity, AppkitAlarmReceiver.class)
                        .setAction(ACTION_SCHEDULE)
                        .putExtra(EXTRA_SCHEDULE_ID, id);
                PendingIntent pi = PendingIntent.getBroadcast(
                        activity, id, intent, pendingFlags(false));
                AlarmManager am = (AlarmManager) activity.getSystemService(Context.ALARM_SERVICE);
                if (am != null) am.cancel(pi);
                pi.cancel();
            } catch (Exception e) {
                Log.e(TAG, "cancelSchedule failed", e);
            }
        });
    }

    /**
     * Backing store for secure storage. Uses EncryptedSharedPreferences (AES via
     * the Android Keystore). Requires API 23+. Returns null if secure storage
     * cannot be initialized — callers MUST check for null and report the error.
     * The result is cached after the first call.
     */
    private SharedPreferences securePrefs() {
        if (securePrefsResolved) {
            return cachedSecurePrefs;
        }
        securePrefsResolved = true;
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) {
            return null;
        }
        try {
            MasterKey key = new MasterKey.Builder(activity)
                    .setKeyScheme(MasterKey.KeyScheme.AES256_GCM)
                    .build();
            cachedSecurePrefs = EncryptedSharedPreferences.create(activity, "appkit_secure", key,
                    EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
                    EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM);
        } catch (Exception e) {
            Log.e(TAG, "securePrefs initialization failed", e);
        }
        return cachedSecurePrefs;
    }

    /** Build a JSON error envelope, safely handling null messages. */
    private String secureError(String msg) {
        try {
            JSONObject o = new JSONObject();
            o.put("ok", false);
            o.put("error", msg != null ? msg : "unknown error");
            return o.toString();
        } catch (Exception ignored) {
            return "{\"ok\":false,\"error\":\"unknown error\"}";
        }
    }

    /** Store a value in secure storage. json: {"key":"...","value":"..."}. Returns JSON envelope. */
    public String secureSet(final String json) {
        try {
            SharedPreferences prefs = securePrefs();
            if (prefs == null) {
                return "{\"ok\":false,\"error\":\"secure storage unavailable\"}";
            }
            JSONObject o = new JSONObject(json);
            String k = o.optString("key", "");
            if (k.isEmpty()) {
                return "{\"ok\":false,\"error\":\"empty key\"}";
            }
            boolean ok = prefs.edit().putString(k, o.optString("value", "")).commit();
            if (!ok) {
                return "{\"ok\":false,\"error\":\"commit failed\"}";
            }
            return "{\"ok\":true}";
        } catch (Exception e) {
            return secureError(e.getMessage());
        }
    }

    /** Read a value from secure storage. Returns JSON envelope with found/value. */
    public String secureGet(final String key) {
        try {
            SharedPreferences prefs = securePrefs();
            if (prefs == null) {
                return "{\"ok\":false,\"error\":\"secure storage unavailable\"}";
            }
            if (key == null || key.isEmpty()) {
                return "{\"ok\":false,\"error\":\"empty key\"}";
            }
            if (!prefs.contains(key)) {
                return "{\"ok\":true,\"found\":false}";
            }
            String value = prefs.getString(key, "");
            // JSON-encode value to prevent injection.
            JSONObject result = new JSONObject();
            result.put("ok", true);
            result.put("found", true);
            result.put("value", value);
            return result.toString();
        } catch (Exception e) {
            return secureError(e.getMessage());
        }
    }

    /** Remove a value from secure storage. Returns JSON envelope. */
    public String secureDelete(final String key) {
        try {
            SharedPreferences prefs = securePrefs();
            if (prefs == null) {
                return "{\"ok\":false,\"error\":\"secure storage unavailable\"}";
            }
            if (key == null || key.isEmpty()) {
                return "{\"ok\":false,\"error\":\"empty key\"}";
            }
            boolean ok = prefs.edit().remove(key).commit();
            if (!ok) {
                return "{\"ok\":false,\"error\":\"commit failed\"}";
            }
            return "{\"ok\":true}";
        } catch (Exception e) {
            return secureError(e.getMessage());
        }
    }

    // MARK: - Mobile features (Phase D: sensors & hardware)

    /**
     * Play a haptic pattern via the Vibrator. type: impact-light|impact-medium|
     * impact-heavy|success|warning|error|selection.
     */
    public void haptic(final String type) {
        try {
            Vibrator vibrator = (Vibrator) activity.getSystemService(Context.VIBRATOR_SERVICE);
            if (vibrator == null || !vibrator.hasVibrator()) return;
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                int effect;
                switch (type) {
                    case "impact-heavy": case "error":
                        effect = VibrationEffect.EFFECT_HEAVY_CLICK; break;
                    case "impact-light": case "selection":
                        effect = VibrationEffect.EFFECT_TICK; break;
                    case "success": case "warning": case "impact-medium": default:
                        effect = VibrationEffect.EFFECT_CLICK; break;
                }
                vibrator.vibrate(VibrationEffect.createPredefined(effect));
            } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                long ms = "impact-heavy".equals(type) || "error".equals(type) ? 40
                        : "impact-light".equals(type) || "selection".equals(type) ? 10 : 20;
                vibrator.vibrate(VibrationEffect.createOneShot(ms, VibrationEffect.DEFAULT_AMPLITUDE));
            } else {
                vibrator.vibrate(20);
            }
        } catch (Exception e) {
            Log.e(TAG, "haptic failed", e);
        }
    }

    private void emitLocationError(String msg) {
        try {
            emitEvent("common:location", new JSONObject().put("error", msg).toString());
        } catch (Exception ignored) {
        }
    }

    private boolean hasLocationPermission() {
        return hasFineLocationPermission()
                || activity.checkSelfPermission("android.permission.ACCESS_COARSE_LOCATION")
                == PackageManager.PERMISSION_GRANTED;
    }

    private boolean hasFineLocationPermission() {
        return activity.checkSelfPermission("android.permission.ACCESS_FINE_LOCATION")
                == PackageManager.PERMISSION_GRANTED;
    }

    public void onRequestPermissionsResult(int requestCode, int[] grantResults) {
        if (requestCode == GENERIC_PERMISSION_REQUEST) {
            boolean granted = grantResults.length > 0
                    && grantResults[0] == PackageManager.PERMISSION_GRANTED;
            String key = pendingPermissionKey;
            pendingPermissionKey = null;
            emitPermissionResult(key != null ? key : "", granted);
            return;
        }
        if (requestCode == LOCATION_PERMISSION_REQUEST) {
            boolean shouldResume = pendingLocationRequest;
            pendingLocationRequest = false;
            if (!shouldResume) {
                return;
            }
            if (pendingBackgroundLocation) {
                pendingBackgroundLocation = false;
                if (hasLocationPermission()) {
                    mainHandler.post(() -> activity.requestPermissions(
                            new String[]{"android.permission.ACCESS_BACKGROUND_LOCATION"},
                            BACKGROUND_LOCATION_REQUEST));
                } else {
                    emitPermissionResult("background_location", false);
                }
                return;
            }
            if (hasLocationPermission()) {
                getLocation();
            } else {
                emitLocationError("location permission denied");
            }
            return;
        }
        if (requestCode == BACKGROUND_LOCATION_REQUEST) {
            boolean granted = grantResults.length > 0
                    && grantResults[0] == PackageManager.PERMISSION_GRANTED;
            emitPermissionResult("background_location", granted);
        }
    }

    /** Report whether a manifest permission has been granted ("true"/"false"). */
    public String hasPermission(String perm) {
        if (perm == null || perm.isEmpty()) return "false";
        return activity.checkSelfPermission(perm) == PackageManager.PERMISSION_GRANTED ? "true" : "false";
    }

    /**
     * Request a runtime permission. payloadJson: {"key":"camera","perm":"android.permission.CAMERA"}.
     * The outcome is emitted as "common:permission" {name, granted}.
     */
    public void requestPermission(final String payloadJson) {
        mainHandler.post(() -> {
            try {
                JSONObject o = new JSONObject(payloadJson);
                String key = o.optString("key", "");
                String perm = o.optString("perm", "");
                if (perm.isEmpty()) return;
                if (activity.checkSelfPermission(perm) == PackageManager.PERMISSION_GRANTED) {
                    emitPermissionResult(key, true);
                    return;
                }
                pendingPermissionKey = key;
                activity.requestPermissions(new String[]{perm}, GENERIC_PERMISSION_REQUEST);
            } catch (Exception e) {
                Log.e(TAG, "requestPermission failed", e);
            }
        });
    }

    private void emitPermissionResult(String key, boolean granted) {
        try {
            JSONObject o = new JSONObject();
            o.put("name", key);
            o.put("granted", granted);
            emitEvent("common:permission", o.toString());
        } catch (Exception ignored) {
        }
    }

    /**
     * Request a one-shot location fix. Emits "common:location"
     * {lat,lng,accuracy} or {error}. Requests ACCESS_FINE_LOCATION on first use.
     */
    public void getLocation() {
        mainHandler.post(() -> {
            try {
                if (!hasLocationPermission()) {
                    pendingLocationRequest = true;
                    activity.requestPermissions(new String[]{
                            "android.permission.ACCESS_FINE_LOCATION",
                            "android.permission.ACCESS_COARSE_LOCATION"}, LOCATION_PERMISSION_REQUEST);
                    return;
                }
                LocationManager lm = (LocationManager) activity.getSystemService(Context.LOCATION_SERVICE);
                if (lm == null) { emitLocationError("location unavailable"); return; }
                Location best = null;
                boolean fineLocation = hasFineLocationPermission();
                String[] providers = fineLocation
                        ? new String[]{LocationManager.GPS_PROVIDER, LocationManager.NETWORK_PROVIDER,
                        LocationManager.PASSIVE_PROVIDER}
                        : new String[]{LocationManager.NETWORK_PROVIDER, LocationManager.PASSIVE_PROVIDER};
                for (String provider : providers) {
                    try {
                        Location l = lm.getLastKnownLocation(provider);
                        if (l != null && (best == null || l.getTime() > best.getTime())) best = l;
                    } catch (SecurityException | IllegalArgumentException ignored) {
                    }
                }
                if (best != null) {
                    emitLocation(best);
                    return;
                }
                // No cached fix: request a single update from whichever provider is enabled.
                String provider = fineLocation && lm.isProviderEnabled(LocationManager.GPS_PROVIDER)
                        ? LocationManager.GPS_PROVIDER
                        : lm.isProviderEnabled(LocationManager.NETWORK_PROVIDER)
                        ? LocationManager.NETWORK_PROVIDER : null;
                if (provider == null) { emitLocationError("no location provider enabled"); return; }
                lm.requestSingleUpdate(provider, new LocationListener() {
                    @Override public void onLocationChanged(Location location) { emitLocation(location); }
                    @Override public void onProviderEnabled(String p) {}
                    @Override public void onProviderDisabled(String p) {}
                    @Override public void onStatusChanged(String p, int s, android.os.Bundle e) {}
                }, Looper.getMainLooper());
            } catch (Exception e) {
                Log.e(TAG, "getLocation failed", e);
                emitLocationError("exception");
            }
        });
    }

    private void emitLocation(Location l) {
        try {
            emitEvent("common:location", new JSONObject()
                    .put("lat", l.getLatitude())
                    .put("lng", l.getLongitude())
                    .put("accuracy", l.getAccuracy()).toString());
        } catch (Exception ignored) {
        }
    }

    /** Start (1) / stop (0) accelerometer updates, streamed as "common:motion". */
    public void setMotion(final int enabled) {
        motionWanted = enabled != 0;
        mainHandler.post(() -> {
            SensorManager sm = (SensorManager) activity.getSystemService(Context.SENSOR_SERVICE);
            if (sm == null) return;
            if (enabled != 0) {
                if (accelListener != null) return;
                Sensor accel = sm.getDefaultSensor(Sensor.TYPE_ACCELEROMETER);
                if (accel == null) { emitEvent("common:motion", "{\"available\":false}"); return; }
                accelListener = new SensorEventListener() {
                    @Override public void onSensorChanged(SensorEvent e) {
                        long now = System.currentTimeMillis();
                        if (now - lastMotionEmit < 100) return; // throttle to ~10 Hz
                        lastMotionEmit = now;
                        try {
                            emitEvent("common:motion", new JSONObject()
                                    .put("x", e.values[0]).put("y", e.values[1])
                                    .put("z", e.values[2]).toString());
                        } catch (Exception ignored) {
                        }
                    }
                    @Override public void onAccuracyChanged(Sensor s, int a) {}
                };
                sm.registerListener(accelListener, accel, SensorManager.SENSOR_DELAY_UI);
            } else if (accelListener != null) {
                sm.unregisterListener(accelListener);
                accelListener = null;
            }
        });
    }

    /** Enable (1) / disable (0) the proximity sensor, reported as "common:proximity". */
    public void setProximity(final int enabled) {
        proximityWanted = enabled != 0;
        mainHandler.post(() -> {
            SensorManager sm = (SensorManager) activity.getSystemService(Context.SENSOR_SERVICE);
            if (sm == null) return;
            if (enabled != 0) {
                if (proximityListener != null) return;
                Sensor prox = sm.getDefaultSensor(Sensor.TYPE_PROXIMITY);
                if (prox == null) { emitEvent("common:proximity", "{\"available\":false}"); return; }
                final float max = prox.getMaximumRange();
                proximityListener = new SensorEventListener() {
                    @Override public void onSensorChanged(SensorEvent e) {
                        boolean near = e.values[0] < max;
                        emitEvent("common:proximity", "{\"near\":" + (near ? "true" : "false") + "}");
                    }
                    @Override public void onAccuracyChanged(Sensor s, int a) {}
                };
                sm.registerListener(proximityListener, prox, SensorManager.SENSOR_DELAY_NORMAL);
            } else if (proximityListener != null) {
                sm.unregisterListener(proximityListener);
                proximityListener = null;
            }
        });
    }

    /**
     * Called when the activity leaves the foreground (onStop): stop the
     * accelerometer and proximity sensor and switch the torch off so none of
     * them drain the battery while the app isn't visible. The "wanted" flags are
     * kept so foregrounding can restore the sensors.
     */
    private void pauseFeaturesForBackground() {
        mainHandler.post(() -> {
            SensorManager sm = (SensorManager) activity.getSystemService(Context.SENSOR_SERVICE);
            if (sm != null) {
                if (accelListener != null) { sm.unregisterListener(accelListener); accelListener = null; }
                if (proximityListener != null) { sm.unregisterListener(proximityListener); proximityListener = null; }
            }
            if (torchOn) {
                setTorch(0); // turns the torch off, emits common:torch and clears torchOn
            }
        });
    }

    /** Re-enable on foreground (onStart) any sensors the user had switched on. */
    private void resumeFeaturesForForeground() {
        if (motionWanted && accelListener == null) setMotion(1);
        if (proximityWanted && proximityListener == null) setProximity(1);
    }

    /** Speak text via TextToSpeech (lazily initialised). */
    public void speak(final String text) {
        mainHandler.post(() -> {
            if (text == null || text.isEmpty()) return;
            if (tts == null) {
                tts = new TextToSpeech(activity, status -> {
                    if (status == TextToSpeech.SUCCESS && tts != null) {
                        tts.setLanguage(Locale.US);
                        tts.speak(text, TextToSpeech.QUEUE_FLUSH, null, "appkit");
                    }
                });
            } else {
                tts.speak(text, TextToSpeech.QUEUE_FLUSH, null, "appkit");
            }
        });
    }

    /** Stop any in-progress speech. */
    public void stopSpeak() {
        mainHandler.post(() -> {
            if (tts != null) tts.stop();
        });
    }

    /** Disk space as {"free":bytes,"total":bytes}. */
    public String getStorageJson() {
        try {
            StatFs stat = new StatFs(activity.getFilesDir().getAbsolutePath());
            long free = stat.getAvailableBytes();
            long total = stat.getTotalBytes();
            return new JSONObject().put("free", free).put("total", total).toString();
        } catch (Exception e) {
            return "{\"free\":0,\"total\":0}";
        }
    }

    /** Absolute path to the app's private internal files directory
     *  (getFilesDir()), suitable for databases and other persistent files. */
    public String getStoragePath() {
        java.io.File dir = activity.getFilesDir();
        return dir != null ? dir.getAbsolutePath() : "";
    }

    /** Battery/power state as {"level":0-1,"charging":bool,"lowPower":bool}. */
    public String getPowerJson() {
        try {
            IntentFilter filter = new IntentFilter(Intent.ACTION_BATTERY_CHANGED);
            android.content.Intent batt = activity.registerReceiver(null, filter);
            float level = -1;
            boolean charging = false;
            if (batt != null) {
                int raw = batt.getIntExtra(BatteryManager.EXTRA_LEVEL, -1);
                int scale = batt.getIntExtra(BatteryManager.EXTRA_SCALE, -1);
                if (raw >= 0 && scale > 0) level = raw / (float) scale;
                int status = batt.getIntExtra(BatteryManager.EXTRA_STATUS, -1);
                charging = status == BatteryManager.BATTERY_STATUS_CHARGING
                        || status == BatteryManager.BATTERY_STATUS_FULL;
            }
            boolean lowPower = false;
            PowerManager pm = (PowerManager) activity.getSystemService(Context.POWER_SERVICE);
            if (pm != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.LOLLIPOP) {
                lowPower = pm.isPowerSaveMode();
            }
            return new JSONObject().put("level", level)
                    .put("charging", charging).put("lowPower", lowPower).toString();
        } catch (Exception e) {
            return "{\"level\":-1,\"charging\":false,\"lowPower\":false}";
        }
    }

    /** Network status as {"connected":bool,"type":"wifi|cellular|ethernet|none"}. */
    public String getNetworkJson() {
        try {
            ConnectivityManager cm =
                    (ConnectivityManager) activity.getSystemService(Context.CONNECTIVITY_SERVICE);
            boolean connected = false;
            String type = "none";
            if (cm != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
                Network net = cm.getActiveNetwork();
                NetworkCapabilities caps = net != null ? cm.getNetworkCapabilities(net) : null;
                if (caps != null) {
                    connected = caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET);
                    if (caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) type = "wifi";
                    else if (caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)) type = "cellular";
                    else if (caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)) type = "ethernet";
                }
            }
            return new JSONObject().put("connected", connected).put("type", type).toString();
        } catch (Exception e) {
            return "{\"connected\":false,\"type\":\"none\"}";
        }
    }

    /**
     * Watch (1) / unwatch (0) the soft keyboard, emitting "common:keyboard"
     * {visible,height} (height in px) via an inset listener on the content view.
     */
    public void setKeyboardWatch(final int enabled) {
        mainHandler.post(() -> {
            final View content = activity.getWindow().getDecorView();
            if (enabled != 0) {
                if (keyboardListener != null) return;
                keyboardListener = (v, insets) -> {
                    int imeHeight = 0;
                    boolean visible;
                    if (Build.VERSION.SDK_INT >= 30) {
                        imeHeight = insets.getInsets(WindowInsets.Type.ime()).bottom;
                        visible = insets.isVisible(WindowInsets.Type.ime());
                    } else {
                        imeHeight = insets.getSystemWindowInsetBottom();
                        visible = imeHeight > 0;
                    }
                    emitKeyboard(visible, imeHeight);
                    return insets;
                };
                content.setOnApplyWindowInsetsListener(keyboardListener);
                content.requestApplyInsets();
            } else if (keyboardListener != null) {
                content.setOnApplyWindowInsetsListener(null);
                keyboardListener = null;
            }
        });
    }

    private void emitKeyboard(boolean visible, int height) {
        try {
            emitEvent("common:keyboard",
                    new JSONObject().put("visible", visible).put("height", height).toString());
        } catch (Exception ignored) {
        }
    }

    /**
     * Toggle FLAG_SECURE (blocks screenshots & screen recording). Reports the new
     * state as "common:screenCapture" {protected}.
     */
    public void setScreenProtect(final int enabled) {
        mainHandler.post(() -> {
            if (enabled != 0) {
                activity.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
            } else {
                activity.getWindow().clearFlags(WindowManager.LayoutParams.FLAG_SECURE);
            }
            emitEvent("common:screenCapture",
                    "{\"protected\":" + (enabled != 0 ? "true" : "false") + "}");
        });
    }

    // MARK: - Mobile features (Phase E: camera & background)

    /** Capture a photo with the system camera. Result → "common:capture" event. */
    public void capturePhoto(final String json) {
        mainHandler.post(() -> {
            if (activity instanceof MainActivity) {
                ((MainActivity) activity).launchCameraCapture(false);
            } else {
                emitEvent("common:capture", "{\"error\":\"camera unavailable\"}");
            }
        });
    }

    /** Capture a video with the system camera. Result → "common:capture" event. */
    public void captureVideo(final String json) {
        mainHandler.post(() -> {
            if (activity instanceof MainActivity) {
                ((MainActivity) activity).launchCameraCapture(true);
            } else {
                emitEvent("common:capture", "{\"error\":\"camera unavailable\"}");
            }
        });
    }

    /**
     * Start a foreground service that keeps the process alive for long-running
     * background work (with an ongoing notification). json: {"title","text"}.
     */
    public void startForegroundService(final String json) {
        mainHandler.post(() -> {
            try {
                String title = "Appkit", text = "Running in the background";
                try {
                    JSONObject o = new JSONObject(json);
                    title = o.optString("title", title);
                    text = o.optString("text", text);
                } catch (Exception ignored) {
                }
                if (Build.VERSION.SDK_INT >= 33 && activity.checkSelfPermission(
                        "android.permission.POST_NOTIFICATIONS") != PackageManager.PERMISSION_GRANTED) {
                    activity.requestPermissions(new String[]{"android.permission.POST_NOTIFICATIONS"}, 1003);
                }
                Intent i = new Intent(activity, AppkitForegroundService.class);
                i.setAction(AppkitForegroundService.ACTION_START);
                i.putExtra("title", title);
                i.putExtra("text", text);
                ContextCompat.startForegroundService(activity, i);
                emitEvent("android:foregroundService", "{\"running\":true}");
            } catch (Exception e) {
                Log.e(TAG, "startForegroundService failed", e);
                emitEvent("android:foregroundService", "{\"running\":false,\"error\":\"failed to start\"}");
            }
        });
    }

    /** Stop the foreground service. */
    public void stopForegroundService() {
        mainHandler.post(() -> {
            try {
                activity.stopService(new Intent(activity, AppkitForegroundService.class));
                emitEvent("android:foregroundService", "{\"running\":false}");
            } catch (Exception e) {
                Log.e(TAG, "stopForegroundService failed", e);
            }
        });
    }

    /**
     * Show a message dialog. optionsJson:
     * {"title": "...", "message": "...",
     *  "buttons": [{"label": "...", "isCancel": bool, "isDefault": bool}]}
     * Calls nativeDialogCallback with the index of the pressed button in the
     * original buttons array, or -1 when dismissed without a matching button.
     */
    public void showMessageDialog(final int callbackID, final String optionsJson) {
        mainHandler.post(() -> {
            try {
                JSONObject options = new JSONObject(optionsJson);
                String title = options.optString("title", "");
                String message = options.optString("message", "");
                JSONArray buttons = options.optJSONArray("buttons");

                AlertDialog.Builder builder = new AlertDialog.Builder(activity);
                builder.setTitle(title);
                builder.setMessage(message);

                int count = buttons != null ? buttons.length() : 0;
                int cancelIndex = -1;
                for (int i = 0; i < count; i++) {
                    if (buttons.getJSONObject(i).optBoolean("isCancel", false)) {
                        cancelIndex = i;
                        break;
                    }
                }
                final int dismissIndex = cancelIndex;
                builder.setOnCancelListener(d -> dialogCallback(callbackID, dismissIndex));

                if (count == 0) {
                    builder.setPositiveButton(android.R.string.ok,
                            (d, w) -> dialogCallback(callbackID, -1));
                } else if (count <= 3) {
                    // Map buttons to AlertDialog slots: the default (or last)
                    // button is positive, the cancel button negative, any
                    // remaining button neutral.
                    int positive = -1;
                    for (int i = 0; i < count; i++) {
                        if (buttons.getJSONObject(i).optBoolean("isDefault", false)) {
                            positive = i;
                            break;
                        }
                    }
                    if (positive == -1) {
                        positive = count - 1;
                        if (positive == cancelIndex && count > 1) {
                            positive = count - 2;
                        }
                    }
                    int negative = cancelIndex;
                    if (negative == -1) {
                        for (int i = count - 1; i >= 0; i--) {
                            if (i != positive) {
                                negative = i;
                                break;
                            }
                        }
                    }
                    int neutral = -1;
                    for (int i = 0; i < count; i++) {
                        if (i != positive && i != negative) {
                            neutral = i;
                            break;
                        }
                    }

                    final int positiveIdx = positive, negativeIdx = negative, neutralIdx = neutral;
                    builder.setPositiveButton(buttons.getJSONObject(positive).optString("label", "OK"),
                            (d, w) -> dialogCallback(callbackID, positiveIdx));
                    if (negative != -1) {
                        builder.setNegativeButton(buttons.getJSONObject(negative).optString("label", "Cancel"),
                                (d, w) -> dialogCallback(callbackID, negativeIdx));
                    }
                    if (neutral != -1) {
                        builder.setNeutralButton(buttons.getJSONObject(neutral).optString("label", ""),
                                (d, w) -> dialogCallback(callbackID, neutralIdx));
                    }
                } else {
                    // More than three buttons: show as a list
                    String[] labels = new String[count];
                    for (int i = 0; i < count; i++) {
                        labels[i] = buttons.getJSONObject(i).optString("label", "");
                    }
                    builder.setItems(labels, (d, which) -> dialogCallback(callbackID, which));
                }

                builder.show();
            } catch (Exception e) {
                Log.e(TAG, "showMessageDialog failed", e);
                dialogCallback(callbackID, -1);
            }
        });
    }

    /**
     * Show the system document picker. optionsJson: {"multiple": bool}.
     * Results flow back through filePickerResult/filePickerDone.
     */
    public void showFilePicker(final int callbackID, final String optionsJson) {
        boolean multiple = false;
        try {
            multiple = new JSONObject(optionsJson).optBoolean("multiple", false);
        } catch (Exception ignored) {
        }
        final boolean allowMultiple = multiple;
        mainHandler.post(() -> {
            if (activity instanceof MainActivity) {
                ((MainActivity) activity).launchFilePicker(callbackID, allowMultiple);
            } else {
                Log.e(TAG, "showFilePicker: activity is not a MainActivity");
                nativeFilePickerDone(callbackID);
            }
        });
    }

    /** Forward a picked file path to Go (package-private, used by MainActivity). */
    void filePickerResult(int callbackID, String path) {
        // The picker completes on a background thread that may outlive shutdown()
        if (initialized) nativeFilePickerResult(callbackID, path);
    }

    /** Signal the end of a file picking session (package-private). */
    void filePickerDone(int callbackID) {
        if (initialized) nativeFilePickerDone(callbackID);
    }

    /** Dialog button callback that no-ops once the Go side is gone. */
    private void dialogCallback(int callbackID, int buttonIndex) {
        if (initialized) nativeDialogCallback(callbackID, buttonIndex);
    }

    // MARK: - Remote control & keep-alive -------------------------------------

    private PowerManager.WakeLock wakeLock = null;

    /**
     * Acquire a partial wake lock so the CPU keeps running while the screen is
     * off. timeoutMs <= 0 acquires without a timeout (call releaseWakeLock).
     */
    public void acquireWakeLock(final int timeoutMs) {
        mainHandler.post(() -> {
            try {
                PowerManager pm = (PowerManager) activity.getSystemService(Context.POWER_SERVICE);
                if (pm == null) return;
                if (wakeLock == null) {
                    wakeLock = pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "appkit:keepalive");
                    wakeLock.setReferenceCounted(false);
                }
                if (timeoutMs > 0) {
                    wakeLock.acquire(timeoutMs);
                } else {
                    wakeLock.acquire();
                }
            } catch (Exception e) {
                Log.e(TAG, "acquireWakeLock failed", e);
            }
        });
    }

    /** Release the keep-alive wake lock if held. */
    public void releaseWakeLock() {
        mainHandler.post(() -> {
            try {
                if (wakeLock != null && wakeLock.isHeld()) {
                    wakeLock.release();
                }
            } catch (Exception e) {
                Log.e(TAG, "releaseWakeLock failed", e);
            }
        });
    }

    /** Open the system dialog asking to exempt the app from battery optimization. */
    public void requestIgnoreBatteryOptimization() {
        mainHandler.post(() -> {
            try {
                PowerManager pm = (PowerManager) activity.getSystemService(Context.POWER_SERVICE);
                if (pm != null && pm.isIgnoringBatteryOptimizations(activity.getPackageName())) {
                    emitEvent("common:keepalive", "{\"ignoringBatteryOptimizations\":true}");
                    return;
                }
                Intent intent = new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS);
                intent.setData(Uri.parse("package:" + activity.getPackageName()));
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
            } catch (Exception e) {
                Log.e(TAG, "requestIgnoreBatteryOptimization failed", e);
            }
        });
    }

    /** Report whether the app is exempt from battery optimization ("true"/"false"). */
    public String isIgnoringBatteryOptimizations() {
        try {
            PowerManager pm = (PowerManager) activity.getSystemService(Context.POWER_SERVICE);
            boolean ignoring = pm != null && pm.isIgnoringBatteryOptimizations(activity.getPackageName());
            return ignoring ? "true" : "false";
        } catch (Exception e) {
            return "false";
        }
    }

    /**
     * Start full keep-alive: foreground service + partial wake lock + battery
     * optimization request. json: {"title","text","wakeLock":bool,"battery":bool}.
     */
    public void keepAlive(final String json) {
        boolean doWake = true;
        boolean doBattery = true;
        String title = "Appkit";
        String text = "Running in the background";
        String payload = "{}";
        try {
            JSONObject o = new JSONObject(json == null || json.isEmpty() ? "{}" : json);
            doWake = o.optBoolean("wakeLock", true);
            doBattery = o.optBoolean("battery", true);
            title = o.optString("title", title);
            text = o.optString("text", text);
            payload = new JSONObject().put("title", title).put("text", text).toString();
        } catch (Exception ignored) {
        }
        if (doBattery) requestIgnoreBatteryOptimization();
        if (doWake) acquireWakeLock(0);
        startForegroundService(payload);
    }

    /** Execute an AccessibilityService global action (back/home/recents/etc.). */
    public void performGlobalAction(final String action) {
        mainHandler.post(() -> {
            if (!AppkitAccessibilityService.performGlobalAction(action)) {
                emitEvent("common:accessibility", "{\"ok\":false,\"error\":\"accessibility service not enabled\"}");
            }
        });
    }

    /** Dispatch a gesture via the accessibility service. json: {"gestures":[...]}. */
    public void dispatchGesture(final String json) {
        mainHandler.post(() -> {
            if (!AppkitAccessibilityService.dispatchGesture(json)) {
                emitEvent("common:accessibility", "{\"ok\":false,\"error\":\"accessibility service not enabled\"}");
            }
        });
    }

    /** True when the accessibility service is enabled and connected. */
    public boolean accessibilityConnected() {
        return AppkitAccessibilityService.isConnected();
    }

    /** Active window's accessibility tree as JSON ({"ok":true,"window":...}). */
    public String accessibilitySnapshot() {
        return AppkitAccessibilityService.snapshot();
    }

    /** Find nodes whose text/desc/id contains query as JSON ({"ok":true,"matches":[...]}). */
    public String accessibilityFind(final String query) {
        return AppkitAccessibilityService.findNodes(query);
    }

    /** Perform a node action (click/longClick/scroll/focus/setText). */
    public void accessibilityNodeAction(final String json) {
        mainHandler.post(() -> {
            boolean ok = AppkitAccessibilityService.nodeAction(json);
            emitEvent("common:accessibility", "{\"ok\":" + ok + ",\"op\":\"nodeAction\"}");
        });
    }

    /** Capture a screenshot; the result arrives as the "common:screenshot" event. */
    public void accessibilityScreenshot() {
        mainHandler.post(() -> AppkitAccessibilityService.screenshot());
    }

    // MARK: - Special access & runtime capabilities ----------------------------

    /** Open Settings > Accessibility so the user can enable the appkit service. */
    public void openAccessibilitySettings() {
        mainHandler.post(() -> {
            try {
                Intent intent = new Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS);
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
            } catch (Exception e) {
                Log.e(TAG, "openAccessibilitySettings failed", e);
            }
        });
    }

    /** True when the app has been granted Usage Access (PACKAGE_USAGE_STATS). */
    public boolean hasUsageAccess() {
        try {
            AppOpsManager ops = (AppOpsManager) activity.getSystemService(Context.APP_OPS_SERVICE);
            if (ops == null) return false;
            int mode = ops.checkOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS,
                    android.os.Process.myUid(), activity.getPackageName());
            return mode == AppOpsManager.MODE_ALLOWED;
        } catch (Exception e) {
            return false;
        }
    }

    /** Open Settings > Usage access. */
    public void requestUsageAccess() {
        mainHandler.post(() -> {
            try {
                Intent intent = new Intent(Settings.ACTION_USAGE_ACCESS_SETTINGS);
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
            } catch (Exception e) {
                Log.e(TAG, "requestUsageAccess failed", e);
            }
        });
    }

    private static int parseUsageInterval(String s) {
        switch (s == null ? "" : s.toLowerCase()) {
            case "weekly": return UsageStatsManager.INTERVAL_WEEKLY;
            case "monthly": return UsageStatsManager.INTERVAL_MONTHLY;
            case "yearly": return UsageStatsManager.INTERVAL_YEARLY;
            case "best": return UsageStatsManager.INTERVAL_BEST;
            case "daily":
            default: return UsageStatsManager.INTERVAL_DAILY;
        }
    }

    /**
     * Query usage stats for a range JSON:
     * {"begin":ms,"end":ms,"interval":"daily|weekly|monthly|yearly|best"}.
     */
    public String usageStatsJson(final String rangeJson) {
        try {
            JSONObject o = new JSONObject(rangeJson == null ? "{}" : rangeJson);
            long begin = o.optLong("begin", System.currentTimeMillis() - 24L * 3600_000L);
            long end = o.optLong("end", System.currentTimeMillis());
            int interval = parseUsageInterval(o.optString("interval", "daily"));
            UsageStatsManager mgr = (UsageStatsManager)
                    activity.getSystemService(Context.USAGE_STATS_SERVICE);
            if (mgr == null) return secureError("usage stats unavailable");
            java.util.List<UsageStats> stats = mgr.queryUsageStats(interval, begin, end);
            JSONArray arr = new JSONArray();
            if (stats != null) {
                for (UsageStats s : stats) {
                    arr.put(new JSONObject()
                            .put("packageName", s.getPackageName())
                            .put("firstTimeStamp", s.getFirstTimeStamp())
                            .put("lastTimeStamp", s.getLastTimeStamp())
                            .put("totalTimeInForeground", s.getTotalTimeInForeground())
                            .put("lastTimeUsed", s.getLastTimeUsed()));
                }
            }
            return new JSONObject().put("ok", true).put("stats", arr).toString();
        } catch (Exception e) {
            return secureError(e.getMessage());
        }
    }

    /** Query usage events for a range JSON: {"begin":ms,"end":ms}. */
    public String usageEventsJson(final String rangeJson) {
        try {
            JSONObject o = new JSONObject(rangeJson == null ? "{}" : rangeJson);
            long begin = o.optLong("begin", System.currentTimeMillis() - 24L * 3600_000L);
            long end = o.optLong("end", System.currentTimeMillis());
            UsageStatsManager mgr = (UsageStatsManager)
                    activity.getSystemService(Context.USAGE_STATS_SERVICE);
            if (mgr == null) return secureError("usage stats unavailable");
            UsageEvents events = mgr.queryEvents(begin, end);
            JSONArray arr = new JSONArray();
            if (events != null) {
                UsageEvents.Event ev = new UsageEvents.Event();
                while (events.hasNextEvent()) {
                    events.getNextEvent(ev);
                    arr.put(new JSONObject()
                            .put("packageName", ev.getPackageName())
                            .put("eventType", ev.getEventType())
                            .put("timeStamp", ev.getTimeStamp()));
                }
            }
            return new JSONObject().put("ok", true).put("events", arr).toString();
        } catch (Exception e) {
            return secureError(e.getMessage());
        }
    }

    /** True when the app has All Files Access (MANAGE_EXTERNAL_STORAGE). */
    public boolean hasAllFilesAccess() {
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                return Environment.isExternalStorageManager();
            }
            return activity.checkSelfPermission("android.permission.WRITE_EXTERNAL_STORAGE")
                    == PackageManager.PERMISSION_GRANTED;
        } catch (Exception e) {
            return false;
        }
    }

    /** Open the system All files access settings screen. */
    public void requestAllFilesAccess() {
        mainHandler.post(() -> {
            try {
                Intent intent;
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    intent = new Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION);
                    intent.setData(Uri.parse("package:" + activity.getPackageName()));
                } else {
                    intent = new Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION);
                }
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
            } catch (Exception e) {
                Log.e(TAG, "requestAllFilesAccess failed", e);
            }
        });
    }

    /** True when the app may request installs of unknown apps. */
    public boolean canInstallUnknownApps() {
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                return activity.getPackageManager().canRequestPackageInstalls();
            }
            return true;
        } catch (Exception e) {
            return false;
        }
    }

    /** Open Settings > Install unknown apps for this app. */
    public void requestInstallUnknownApps() {
        mainHandler.post(() -> {
            try {
                Intent intent = new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES);
                intent.setData(Uri.parse("package:" + activity.getPackageName()));
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
            } catch (Exception e) {
                Log.e(TAG, "requestInstallUnknownApps failed", e);
            }
        });
    }

    /** Present the system installer for an APK at the given path. */
    public void installApk(final String path) {
        mainHandler.post(() -> {
            try {
                if (path == null || path.isEmpty()) {
                    emitEvent("common:install", "{\"ok\":false,\"error\":\"empty path\"}");
                    return;
                }
                java.io.File src = new java.io.File(path);
                if (!src.exists()) {
                    emitEvent("common:install", "{\"ok\":false,\"error\":\"file not found\"}");
                    return;
                }
                java.io.File dir = new java.io.File(activity.getFilesDir(), "apk");
                if (!dir.exists()) dir.mkdirs();
                java.io.File dest = new java.io.File(dir,
                        src.getName().toLowerCase().endsWith(".apk") ? src.getName() : "install.apk");
                try (java.io.InputStream in = new java.io.FileInputStream(src);
                     java.io.OutputStream out = new java.io.FileOutputStream(dest)) {
                    byte[] buf = new byte[8192];
                    int n;
                    while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
                }
                Uri uri = FileProvider.getUriForFile(activity,
                        activity.getPackageName() + ".fileprovider", dest);
                Intent intent = new Intent(Intent.ACTION_VIEW);
                intent.setDataAndType(uri, "application/vnd.android.package-archive");
                intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION
                        | Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
                emitEvent("common:install", "{\"ok\":true}");
            } catch (Exception e) {
                Log.e(TAG, "installApk failed", e);
                emitEvent("common:install", "{\"ok\":false,\"error\":\"installer unavailable\"}");
            }
        });
    }

    /** True when the app has WRITE_SETTINGS access. */
    public boolean canWriteSettings() {
        try {
            return Settings.System.canWrite(activity);
        } catch (Exception e) {
            return false;
        }
    }

    /** Open Settings > Modify system settings for this app. */
    public void requestWriteSettings() {
        mainHandler.post(() -> {
            try {
                Intent intent = new Intent(Settings.ACTION_MANAGE_WRITE_SETTINGS);
                intent.setData(Uri.parse("package:" + activity.getPackageName()));
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
            } catch (Exception e) {
                Log.e(TAG, "requestWriteSettings failed", e);
            }
        });
    }

    private String namespaceGet(String ns, String key) {
        android.content.ContentResolver cr = activity.getContentResolver();
        switch (ns == null ? "system" : ns) {
            case "secure": return Settings.Secure.getString(cr, key);
            case "global": return Settings.Global.getString(cr, key);
            case "system":
            default: return Settings.System.getString(cr, key);
        }
    }

    private boolean namespaceSet(String ns, String key, String value) {
        android.content.ContentResolver cr = activity.getContentResolver();
        switch (ns == null ? "system" : ns) {
            case "secure": return Settings.Secure.putString(cr, key, value);
            case "global": return Settings.Global.putString(cr, key, value);
            case "system":
            default: return Settings.System.putString(cr, key, value);
        }
    }

    /** Read a system setting: {"namespace":"system|secure|global","key":"..."}. */
    public String systemSettingGet(final String reqJson) {
        try {
            JSONObject req = new JSONObject(reqJson == null ? "{}" : reqJson);
            String key = req.optString("key", "");
            if (key.isEmpty()) return secureError("empty key");
            String value = namespaceGet(req.optString("namespace", "system"), key);
            return new JSONObject().put("ok", true).put("value", value).toString();
        } catch (Exception e) {
            return secureError(e.getMessage());
        }
    }

    /** Write a system setting: {"namespace":..,"key":..,"value":..}. */
    public String systemSettingSet(final String reqJson) {
        try {
            JSONObject req = new JSONObject(reqJson == null ? "{}" : reqJson);
            String key = req.optString("key", "");
            if (key.isEmpty()) return secureError("empty key");
            boolean ok = namespaceSet(req.optString("namespace", "system"), key,
                    req.optString("value", ""));
            if (!ok) return secureError("write failed");
            return "{\"ok\":true}";
        } catch (Exception e) {
            return secureError(e.getMessage());
        }
    }

    /** True when the app can read/modify Do Not Disturb. */
    public boolean hasNotificationPolicyAccess() {
        try {
            NotificationManager nm =
                    (NotificationManager) activity.getSystemService(Context.NOTIFICATION_SERVICE);
            return nm != null && nm.isNotificationPolicyAccessGranted();
        } catch (Exception e) {
            return false;
        }
    }

    /** Open Settings > Do Not Disturb access. */
    public void requestNotificationPolicyAccess() {
        mainHandler.post(() -> {
            try {
                Intent intent = new Intent(Settings.ACTION_NOTIFICATION_POLICY_ACCESS_SETTINGS);
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
            } catch (Exception e) {
                Log.e(TAG, "requestNotificationPolicyAccess failed", e);
            }
        });
    }

    /** Current interruption filter + notification policy as JSON. */
    public String notificationPolicyJson() {
        try {
            NotificationManager nm =
                    (NotificationManager) activity.getSystemService(Context.NOTIFICATION_SERVICE);
            if (nm == null) return secureError("notification manager unavailable");
            int filter = nm.getCurrentInterruptionFilter();
            NotificationManager.Policy p = nm.getNotificationPolicy();
            JSONObject policy = new JSONObject();
            if (p != null) {
                policy.put("priorityCallers", p.priorityCallSenders);
                policy.put("priorityCategories", p.priorityCategories);
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    policy.put("priorityMessageCategories", p.priorityMessageSenders);
                }
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    policy.put("priorityConversationCategories", p.priorityConversationSenders);
                    policy.put("suppressedEffects", p.suppressedVisualEffects);
                }
            }
            return new JSONObject().put("ok", true).put("filter", filter)
                    .put("policy", policy).toString();
        } catch (Exception e) {
            return secureError(e.getMessage());
        }
    }

    /** Set the Do Not Disturb interruption filter. */
    public void setInterruptionFilter(final int filter) {
        mainHandler.post(() -> {
            try {
                NotificationManager nm =
                        (NotificationManager) activity.getSystemService(Context.NOTIFICATION_SERVICE);
                if (nm != null) nm.setInterruptionFilter(filter);
            } catch (Exception e) {
                Log.e(TAG, "setInterruptionFilter failed", e);
            }
        });
    }

    /** Update the Do Not Disturb policy from JSON. */
    public void setNotificationPolicy(final String json) {
        mainHandler.post(() -> {
            try {
                JSONObject o = new JSONObject(json == null ? "{}" : json);
                int cats = o.optInt("priorityCategories", 0);
                int callers = o.optInt("priorityCallers",
                        NotificationManager.Policy.PRIORITY_SENDERS_ANY);
                int messages = o.optInt("priorityMessageCategories", 0);
                NotificationManager.Policy p;
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    // -1 leaves the public suppressed-effects and conversation
                    // fields unset, matching the 3-arg constructor's defaults.
                    p = new NotificationManager.Policy(cats, callers, messages,
                            o.optInt("suppressedEffects", -1),
                            o.optInt("priorityConversationCategories", -1));
                } else {
                    p = new NotificationManager.Policy(cats, callers, messages);
                }
                NotificationManager nm =
                        (NotificationManager) activity.getSystemService(Context.NOTIFICATION_SERVICE);
                if (nm != null) nm.setNotificationPolicy(p);
            } catch (Exception e) {
                Log.e(TAG, "setNotificationPolicy failed", e);
            }
        });
    }

    /** True when exact alarms are permitted (API 31+; always true before). */
    public boolean canScheduleExactAlarms() {
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                AlarmManager am = (AlarmManager) activity.getSystemService(Context.ALARM_SERVICE);
                return am != null && am.canScheduleExactAlarms();
            }
            return true;
        } catch (Exception e) {
            return false;
        }
    }

    /** Open Settings > Alarms & reminders for this app (API 31+). */
    public void requestExactAlarmAccess() {
        mainHandler.post(() -> {
            try {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                    Intent intent = new Intent(Settings.ACTION_REQUEST_SCHEDULE_EXACT_ALARM);
                    intent.setData(Uri.parse("package:" + activity.getPackageName()));
                    intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                    activity.startActivity(intent);
                }
            } catch (Exception e) {
                Log.e(TAG, "requestExactAlarmAccess failed", e);
            }
        });
    }

    private void emitExactAlarmState() {
        try {
            emitEvent("common:exactAlarm",
                    "{\"canScheduleExactAlarms\":"
                            + (canScheduleExactAlarms() ? "true" : "false") + "}");
        } catch (Exception ignored) {
        }
    }

    // MARK: - Notification access -------------------------------------------------

    /** True when the notification listener service is connected. */
    public boolean notificationListenerConnected() {
        return AppkitNotificationListenerService.isConnected();
    }

    /** Open Settings > Notification access. */
    public void requestNotificationAccess() {
        mainHandler.post(() -> {
            try {
                Intent intent = new Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS);
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                activity.startActivity(intent);
            } catch (Exception e) {
                Log.e(TAG, "requestNotificationAccess failed", e);
            }
        });
    }

    /** Currently-posted notifications as JSON. */
    public String activeNotificationsJson() {
        return AppkitNotificationListenerService.activeNotifications();
    }

    // MARK: - Device administration ----------------------------------------------

    private ComponentName deviceAdminComponent() {
        return new ComponentName(activity, AppkitDeviceAdminReceiver.class);
    }

    private DevicePolicyManager devicePolicyManager() {
        return (DevicePolicyManager) activity.getSystemService(Context.DEVICE_POLICY_SERVICE);
    }

    /** True when the appkit device admin is active. */
    public boolean deviceAdminActive() {
        try {
            DevicePolicyManager dpm = devicePolicyManager();
            return dpm != null && dpm.isAdminActive(deviceAdminComponent());
        } catch (Exception e) {
            return false;
        }
    }

    /** Open the system "Activate device admin" dialog. */
    public void requestDeviceAdmin() {
        mainHandler.post(() -> {
            try {
                Intent intent = new Intent(DevicePolicyManager.ACTION_ADD_DEVICE_ADMIN);
                intent.putExtra(DevicePolicyManager.EXTRA_DEVICE_ADMIN, deviceAdminComponent());
                intent.putExtra(DevicePolicyManager.EXTRA_ADD_EXPLANATION,
                        "Enable device administration for appkit");
                activity.startActivity(intent);
            } catch (Exception e) {
                Log.e(TAG, "requestDeviceAdmin failed", e);
            }
        });
    }

    /** Deactivate the appkit device admin. */
    public void removeDeviceAdmin() {
        mainHandler.post(() -> {
            try {
                DevicePolicyManager dpm = devicePolicyManager();
                if (dpm != null) dpm.removeActiveAdmin(deviceAdminComponent());
            } catch (Exception e) {
                Log.e(TAG, "removeDeviceAdmin failed", e);
            }
        });
    }

    /** Lock the device immediately (requires active device admin). */
    public void lockNow() {
        mainHandler.post(() -> {
            try {
                DevicePolicyManager dpm = devicePolicyManager();
                if (dpm != null) dpm.lockNow();
            } catch (Exception e) {
                Log.e(TAG, "lockNow failed", e);
            }
        });
    }

    /** Perform a factory reset (requires active device admin; irreversible). */
    public void wipeData() {
        mainHandler.post(() -> {
            try {
                DevicePolicyManager dpm = devicePolicyManager();
                if (dpm != null) dpm.wipeData(0);
            } catch (Exception e) {
                Log.e(TAG, "wipeData failed", e);
            }
        });
    }

    /** Reboot the device (requires active device admin). */
    public void reboot() {
        mainHandler.post(() -> {
            try {
                DevicePolicyManager dpm = devicePolicyManager();
                if (dpm != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                    dpm.reboot(deviceAdminComponent());
                }
            } catch (Exception e) {
                Log.e(TAG, "reboot failed", e);
            }
        });
    }

    /** Reset the device password; payload {"password":"..","flags":0}. Returns "true"/"false". */
    public String resetPassword(final String json) {
        try {
            JSONObject o = new JSONObject(json == null ? "{}" : json);
            DevicePolicyManager dpm = devicePolicyManager();
            if (dpm == null) return "false";
            boolean ok = dpm.resetPassword(o.optString("password", ""), o.optInt("flags", 0));
            return ok ? "true" : "false";
        } catch (Exception e) {
            Log.e(TAG, "resetPassword failed", e);
            return "false";
        }
    }

    /** Set the minimum password length policy. */
    public void setPasswordMinimumLength(final int n) {
        mainHandler.post(() -> {
            try {
                DevicePolicyManager dpm = devicePolicyManager();
                if (dpm != null) dpm.setPasswordMinimumLength(deviceAdminComponent(), n);
            } catch (Exception e) {
                Log.e(TAG, "setPasswordMinimumLength failed", e);
            }
        });
    }

    /** Set the password quality policy. */
    public void setPasswordQuality(final int quality) {
        mainHandler.post(() -> {
            try {
                DevicePolicyManager dpm = devicePolicyManager();
                if (dpm != null) dpm.setPasswordQuality(deviceAdminComponent(), quality);
            } catch (Exception e) {
                Log.e(TAG, "setPasswordQuality failed", e);
            }
        });
    }

    /** Set the maximum time to lock (ms) policy. */
    public void setMaximumTimeToLock(final int ms) {
        mainHandler.post(() -> {
            try {
                DevicePolicyManager dpm = devicePolicyManager();
                if (dpm != null) dpm.setMaximumTimeToLock(deviceAdminComponent(), (long) ms);
            } catch (Exception e) {
                Log.e(TAG, "setMaximumTimeToLock failed", e);
            }
        });
    }

    /** Set the failed-passwords-for-wipe policy. */
    public void setMaximumFailedPasswordsForWipe(final int n) {
        mainHandler.post(() -> {
            try {
                DevicePolicyManager dpm = devicePolicyManager();
                if (dpm != null) dpm.setMaximumFailedPasswordsForWipe(deviceAdminComponent(), n);
            } catch (Exception e) {
                Log.e(TAG, "setMaximumFailedPasswordsForWipe failed", e);
            }
        });
    }

    // MARK: - Background location -------------------------------------------------

    private static final int BACKGROUND_LOCATION_REQUEST = 1004;
    private boolean pendingBackgroundLocation = false;

    /** True when ACCESS_BACKGROUND_LOCATION has been granted. */
    public boolean hasBackgroundLocation() {
        try {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
                // Before API 29 there is no separate background-location grant.
                return hasLocationPermission();
            }
            return activity.checkSelfPermission("android.permission.ACCESS_BACKGROUND_LOCATION")
                    == PackageManager.PERMISSION_GRANTED;
        } catch (Exception e) {
            return false;
        }
    }

    /** Request ACCESS_BACKGROUND_LOCATION (ordered after foreground location). */
    public void requestBackgroundLocation() {
        mainHandler.post(() -> {
            try {
                if (hasBackgroundLocation()) {
                    emitPermissionResult("background_location", true);
                    return;
                }
                if (!hasLocationPermission()) {
                    pendingBackgroundLocation = true;
                    pendingLocationRequest = true;
                    activity.requestPermissions(new String[]{
                            "android.permission.ACCESS_FINE_LOCATION",
                            "android.permission.ACCESS_COARSE_LOCATION"},
                            LOCATION_PERMISSION_REQUEST);
                    return;
                }
                pendingBackgroundLocation = true;
                activity.requestPermissions(
                        new String[]{"android.permission.ACCESS_BACKGROUND_LOCATION"},
                        BACKGROUND_LOCATION_REQUEST);
            } catch (Exception e) {
                Log.e(TAG, "requestBackgroundLocation failed", e);
            }
        });
    }

    /** Start continuous background location updates via a foreground service. */
    public void startLocationUpdates(final String json) {
        mainHandler.post(() -> {
            try {
                long minTimeMs = 5000L;
                float minDistanceM = 0f;
                try {
                    JSONObject o = new JSONObject(json == null ? "{}" : json);
                    minTimeMs = o.optLong("minTimeMs", minTimeMs);
                    minDistanceM = (float) o.optDouble("minDistanceM", minDistanceM);
                } catch (Exception ignored) {
                }
                if (Build.VERSION.SDK_INT >= 33 && activity.checkSelfPermission(
                        "android.permission.POST_NOTIFICATIONS") != PackageManager.PERMISSION_GRANTED) {
                    activity.requestPermissions(
                            new String[]{"android.permission.POST_NOTIFICATIONS"}, 1005);
                }
                Intent i = new Intent(activity, AppkitLocationService.class);
                i.setAction(AppkitLocationService.ACTION_START);
                i.putExtra("minTimeMs", minTimeMs);
                i.putExtra("minDistanceM", minDistanceM);
                ContextCompat.startForegroundService(activity, i);
            } catch (Exception e) {
                Log.e(TAG, "startLocationUpdates failed", e);
            }
        });
    }

    /** Stop continuous background location updates. */
    public void stopLocationUpdates() {
        mainHandler.post(() -> {
            try {
                activity.stopService(new Intent(activity, AppkitLocationService.class));
            } catch (Exception e) {
                Log.e(TAG, "stopLocationUpdates failed", e);
            }
        });
    }

    // MARK: - VPN ------------------------------------------------------------------

    /** Start the VPN tunnel (handles the consent prompt when required). */
    public void startVpn(final String json) {
        mainHandler.post(() -> {
            try {
                if (AppkitVpnService.isRunning()) {
                    emitEvent("android:vpnState", AppkitVpnService.getState());
                    return;
                }
                Intent prepare = VpnService.prepare(activity);
                if (prepare != null) {
                    AppkitVpnService.pendingConfig = json;
                    activity.startActivityForResult(prepare, MainActivity.VPN_REQUEST);
                    return;
                }
                AppkitVpnService.start(activity, json);
            } catch (Exception e) {
                Log.e(TAG, "startVpn failed", e);
                emitEvent("android:vpnState", "{\"connected\":false,\"error\":\"start failed\"}");
            }
        });
    }

    /** Result of the system VPN consent prompt. */
    public void vpnPrepareResult(final boolean ok) {
        if (ok) {
            AppkitVpnService.start(activity, AppkitVpnService.pendingConfig);
        } else {
            emitEvent("android:vpnState", "{\"connected\":false,\"error\":\"consent denied\"}");
        }
    }

    /** Stop the VPN tunnel. */
    public void stopVpn() {
        mainHandler.post(() -> {
            try {
                AppkitVpnService.stop(activity);
            } catch (Exception e) {
                Log.e(TAG, "stopVpn failed", e);
            }
        });
    }

    /** Current VPN state JSON. */
    public String getVpnState() {
        return AppkitVpnService.getState();
    }

    // MARK: - Call screening -------------------------------------------------------

    /** True when the app holds the ROLE_CALL_SCREENING role. */
    public boolean hasCallScreeningRole() {
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                RoleManager rm = (RoleManager) activity.getSystemService(Context.ROLE_SERVICE);
                return rm != null && rm.isRoleHeld(RoleManager.ROLE_CALL_SCREENING);
            }
            return false;
        } catch (Exception e) {
            return false;
        }
    }

    /** Open the system request to become the call-screening app. */
    public void requestCallScreeningRole() {
        mainHandler.post(() -> {
            try {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    RoleManager rm = (RoleManager) activity.getSystemService(Context.ROLE_SERVICE);
                    if (rm != null && rm.isRoleAvailable(RoleManager.ROLE_CALL_SCREENING)) {
                        Intent intent = rm.createRequestRoleIntent(RoleManager.ROLE_CALL_SCREENING);
                        activity.startActivityForResult(intent, 7006);
                    }
                }
            } catch (Exception e) {
                Log.e(TAG, "requestCallScreeningRole failed", e);
            }
        });
    }

    private void emitCallScreeningRole() {
        try {
            emitEvent("common:callScreeningRole",
                    "{\"granted\":" + (hasCallScreeningRole() ? "true" : "false") + "}");
        } catch (Exception ignored) {
        }
    }

    // MARK: - Firebase Cloud Messaging (injected when push.fcm is enabled) --------
{{FCM_BRIDGE}}
}
