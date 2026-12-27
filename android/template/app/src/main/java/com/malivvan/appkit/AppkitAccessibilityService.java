package com.malivvan.appkit;

import android.accessibilityservice.AccessibilityService;
import android.accessibilityservice.AccessibilityServiceInfo;
import android.accessibilityservice.GestureDescription;
import android.graphics.Bitmap;
import android.graphics.Path;
import android.graphics.Rect;
import android.os.Build;
import android.os.Bundle;
import android.util.Base64;
import android.util.Log;
import android.view.Display;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;

/**
 * AppkitAccessibilityService enables remote UI control: global actions
 * (back/home/recents), gesture dispatch (tap/swipe/long-press), UI-tree
 * introspection (snapshot/find) and node-level actions (click/setText/scroll),
 * screenshot capture, and a stream of accessibility events. It is only active
 * once the user enables it in Settings > Accessibility.
 */
public class AppkitAccessibilityService extends AccessibilityService {
    private static final String TAG = "AppkitAccessibility";
    private static final int MAX_DEPTH = 40;
    private static final int MAX_CHILDREN = 200;
    private static volatile AppkitAccessibilityService instance = null;

    // Native callbacks (implemented in Go) so events reach Go/JS even without a
    // live Activity/bridge instance.
    private static native void nativeAccessibilityEvent(String name, String json);
    private static native void nativeAccessibilityState(boolean connected);

    @Override
    protected void onServiceConnected() {
        super.onServiceConnected();
        instance = this;
        try {
            AccessibilityServiceInfo info = getServiceInfo();
            if (info != null) {
                info.flags |= AccessibilityServiceInfo.FLAG_RETRIEVE_INTERACTIVE_WINDOWS
                        | AccessibilityServiceInfo.FLAG_REPORT_VIEW_IDS;
                setServiceInfo(info);
            }
        } catch (Exception e) {
            Log.e(TAG, "onServiceConnected failed", e);
        }
        Log.i(TAG, "Appkit accessibility service connected");
        try {
            nativeAccessibilityState(true);
        } catch (Throwable ignored) {
        }
    }

    @Override
    public void onAccessibilityEvent(AccessibilityEvent event) {
        if (event == null) return;
        try {
            JSONObject o = new JSONObject();
            o.put("type", event.getEventType());
            if (event.getPackageName() != null) o.put("package", event.getPackageName().toString());
            if (event.getClassName() != null) o.put("class", event.getClassName().toString());
            if (event.getText() != null) o.put("text", event.getText().toString());
            emit("android:accessibilityEvent", o.toString());
        } catch (Exception ignored) {
        }
    }

    @Override
    public void onInterrupt() {
    }

    @Override
    public void onDestroy() {
        instance = null;
        try {
            nativeAccessibilityState(false);
        } catch (Throwable ignored) {
        }
        super.onDestroy();
    }

    private static void emit(String name, String json) {
        try {
            nativeAccessibilityEvent(name, json);
        } catch (Throwable ignored) {
        }
    }

    /** True when the service is connected and enabled. */
    public static boolean isConnected() {
        return instance != null;
    }

    /** Perform a global action by name. Returns false if the service is inactive. */
    public static boolean performGlobalAction(String action) {
        AppkitAccessibilityService svc = instance;
        if (svc == null) return false;
        int code;
        switch (action == null ? "" : action.toLowerCase()) {
            case "back": code = GLOBAL_ACTION_BACK; break;
            case "home": code = GLOBAL_ACTION_HOME; break;
            case "recents": code = GLOBAL_ACTION_RECENTS; break;
            case "notifications": code = GLOBAL_ACTION_NOTIFICATIONS; break;
            case "quicksettings": code = GLOBAL_ACTION_QUICK_SETTINGS; break;
            case "power": code = GLOBAL_ACTION_POWER_DIALOG; break;
            case "lock": code = GLOBAL_ACTION_LOCK_SCREEN; break;
            case "screenshot": code = GLOBAL_ACTION_TAKE_SCREENSHOT; break;
            default: return false;
        }
        try {
            return svc.performGlobalAction(code);
        } catch (Exception e) {
            Log.e(TAG, "performGlobalAction failed", e);
            return false;
        }
    }

    /**
     * Dispatch a gesture from JSON:
     * {"gestures":[{"type":"tap|swipe|longpress","x":..,"y":..,"x2":..,"y2":..,"duration":ms}]}
     */
    public static boolean dispatchGesture(String json) {
        AppkitAccessibilityService svc = instance;
        if (svc == null) return false;
        try {
            JSONObject root = new JSONObject(json);
            JSONArray gestures = root.optJSONArray("gestures");
            if (gestures == null || gestures.length() == 0) return false;
            GestureDescription.Builder builder = new GestureDescription.Builder();
            for (int i = 0; i < gestures.length(); i++) {
                JSONObject g = gestures.getJSONObject(i);
                String type = g.optString("type", "tap");
                float x = (float) g.optDouble("x", 0);
                float y = (float) g.optDouble("y", 0);
                float x2 = (float) g.optDouble("x2", x);
                float y2 = (float) g.optDouble("y2", y);
                long duration = (long) g.optLong("duration", type.equals("tap") ? 40 : 300);
                Path path = new Path();
                path.moveTo(x, y);
                if (type.equals("swipe")) {
                    path.lineTo(x2, y2);
                }
                builder.addStroke(new GestureDescription.StrokeDescription(path, 0, duration));
            }
            return svc.dispatchGesture(builder.build(), null, null);
        } catch (Exception e) {
            Log.e(TAG, "dispatchGesture failed", e);
            return false;
        }
    }

    /** Serialize the active window's accessibility tree as {"ok":true,"window":...}. */
    public static String snapshot() {
        AppkitAccessibilityService svc = instance;
        if (svc == null) return errorJSON("accessibility service not enabled");
        try {
            AccessibilityNodeInfo root = svc.getRootInActiveWindow();
            if (root == null) return errorJSON("no active window");
            int[] counter = new int[]{0};
            JSONObject out = new JSONObject();
            out.put("ok", true);
            out.put("window", nodeToJson(root, "0", 0, counter));
            return out.toString();
        } catch (Exception e) {
            return errorJSON(String.valueOf(e.getMessage()));
        }
    }

    private static String errorJSON(String msg) {
        try {
            return new JSONObject()
                    .put("ok", false)
                    .put("error", msg != null ? msg : "error")
                    .toString();
        } catch (Exception e) {
            return "{\"ok\":false,\"error\":\"error\"}";
        }
    }

    private static JSONObject nodeToJson(AccessibilityNodeInfo n, String key, int depth, int[] counter)
            throws Exception {
        JSONObject o = new JSONObject();
        o.put("key", key);
        if (n.getViewIdResourceName() != null) o.put("id", n.getViewIdResourceName());
        if (n.getClassName() != null) o.put("class", n.getClassName().toString());
        if (n.getText() != null) o.put("text", n.getText().toString());
        if (n.getContentDescription() != null) o.put("desc", n.getContentDescription().toString());
        Rect b = new Rect();
        n.getBoundsInScreen(b);
        o.put("bounds", new JSONObject()
                .put("x", b.left).put("y", b.top).put("w", b.width()).put("h", b.height()));
        o.put("clickable", n.isClickable());
        o.put("editable", n.isEditable());
        o.put("scrollable", n.isScrollable());
        o.put("enabled", n.isEnabled());
        o.put("focusable", n.isFocusable());
        o.put("focused", n.isFocused());
        if (depth < MAX_DEPTH && counter[0] < 2000) {
            JSONArray children = new JSONArray();
            int count = Math.min(n.getChildCount(), MAX_CHILDREN);
            for (int i = 0; i < count; i++) {
                AccessibilityNodeInfo c = n.getChild(i);
                if (c == null) continue;
                counter[0]++;
                children.put(nodeToJson(c, key + "/" + i, depth + 1, counter));
            }
            o.put("children", children);
        }
        return o;
    }

    /** Find nodes whose text/desc/id contains query, as {"ok":true,"matches":[...]}. */
    public static String findNodes(String query) {
        AppkitAccessibilityService svc = instance;
        if (svc == null) return errorJSON("accessibility service not enabled");
        try {
            AccessibilityNodeInfo root = svc.getRootInActiveWindow();
            if (root == null) return errorJSON("no active window");
            JSONArray matches = new JSONArray();
            String q = query == null ? "" : query.toLowerCase();
            collectMatches(root, "0", q, matches, 0);
            return new JSONObject().put("ok", true).put("matches", matches).toString();
        } catch (Exception e) {
            return errorJSON(String.valueOf(e.getMessage()));
        }
    }

    private static void collectMatches(AccessibilityNodeInfo n, String key, String q,
                                       JSONArray matches, int depth) throws Exception {
        if (n == null || depth > MAX_DEPTH || matches.length() >= 100) return;
        String text = n.getText() != null ? n.getText().toString() : "";
        String desc = n.getContentDescription() != null ? n.getContentDescription().toString() : "";
        String id = n.getViewIdResourceName() != null ? n.getViewIdResourceName() : "";
        if (!q.isEmpty() && (text.toLowerCase().contains(q)
                || desc.toLowerCase().contains(q)
                || id.toLowerCase().contains(q))) {
            Rect b = new Rect();
            n.getBoundsInScreen(b);
            matches.put(new JSONObject()
                    .put("key", key)
                    .put("text", text)
                    .put("desc", desc)
                    .put("id", id)
                    .put("bounds", new JSONObject()
                            .put("x", b.left).put("y", b.top)
                            .put("w", b.width()).put("h", b.height())));
        }
        int count = Math.min(n.getChildCount(), MAX_CHILDREN);
        for (int i = 0; i < count; i++) {
            AccessibilityNodeInfo c = n.getChild(i);
            if (c != null) collectMatches(c, key + "/" + i, q, matches, depth + 1);
        }
    }

    /**
     * Perform an action on a node addressed by snapshot key.
     * json: {"key":"0/1/2","action":"click|longClick|scrollForward|scrollBackward|focus|setText","text":"..."}
     */
    public static boolean nodeAction(String json) {
        AppkitAccessibilityService svc = instance;
        if (svc == null) return false;
        try {
            JSONObject o = new JSONObject(json);
            String key = o.optString("key", "");
            String action = o.optString("action", "click");
            String text = o.optString("text", "");
            AccessibilityNodeInfo root = svc.getRootInActiveWindow();
            if (root == null) return false;
            AccessibilityNodeInfo node = findByKey(root, key);
            if (node == null) return false;
            switch (action) {
                case "click":
                    return node.performAction(AccessibilityNodeInfo.ACTION_CLICK);
                case "longClick":
                    return node.performAction(AccessibilityNodeInfo.ACTION_LONG_CLICK);
                case "scrollForward":
                    return node.performAction(AccessibilityNodeInfo.ACTION_SCROLL_FORWARD);
                case "scrollBackward":
                    return node.performAction(AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD);
                case "focus":
                    return node.performAction(AccessibilityNodeInfo.ACTION_FOCUS);
                case "setText":
                    Bundle args = new Bundle();
                    args.putCharSequence(
                            AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, text);
                    return node.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args);
                default:
                    return false;
            }
        } catch (Exception e) {
            Log.e(TAG, "nodeAction failed", e);
            return false;
        }
    }

    private static AccessibilityNodeInfo findByKey(AccessibilityNodeInfo root, String key) {
        if (root == null) return null;
        if (key == null || key.isEmpty() || key.equals("0")) return root;
        String[] parts = key.split("/");
        AccessibilityNodeInfo cur = root;
        for (int i = 1; i < parts.length; i++) {
            int idx;
            try {
                idx = Integer.parseInt(parts[i]);
            } catch (Exception e) {
                return null;
            }
            if (cur == null || idx < 0 || idx >= cur.getChildCount()) return null;
            cur = cur.getChild(idx);
        }
        return cur;
    }

    /**
     * Capture a screenshot (API 30+) and emit it as the "common:screenshot"
     * event: {"ok":true,"mime":"image/png","data":"<base64>"} or {"ok":false,...}.
     */
    public static void screenshot() {
        AppkitAccessibilityService svc = instance;
        if (svc == null) {
            emit("common:screenshot", "{\"ok\":false,\"error\":\"accessibility service not enabled\"}");
            return;
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) {
            emit("common:screenshot", "{\"ok\":false,\"error\":\"screenshot requires Android 11+\"}");
            return;
        }
        try {
            svc.takeScreenshot(Display.DEFAULT_DISPLAY, svc.getMainExecutor(),
                    new AccessibilityService.TakeScreenshotCallback() {
                        @Override
                        public void onSuccess(AccessibilityService.ScreenshotResult result) {
                            try {
                                Bitmap bmp = Bitmap.wrapHardwareBuffer(
                                        result.getHardwareBuffer(), result.getColorSpace());
                                if (bmp == null) {
                                    emit("common:screenshot", "{\"ok\":false,\"error\":\"decode failed\"}");
                                    return;
                                }
                                ByteArrayOutputStream baos = new ByteArrayOutputStream();
                                bmp.compress(Bitmap.CompressFormat.PNG, 100, baos);
                                bmp.recycle();
                                result.getHardwareBuffer().close();
                                String b64 = Base64.encodeToString(
                                        baos.toByteArray(), Base64.NO_WRAP);
                                emit("common:screenshot", new JSONObject()
                                        .put("ok", true)
                                        .put("mime", "image/png")
                                        .put("data", b64)
                                        .toString());
                            } catch (Exception e) {
                                emit("common:screenshot",
                                        "{\"ok\":false,\"error\":\"encode failed\"}");
                            }
                        }

                        @Override
                        public void onFailure(int errorCode) {
                            emit("common:screenshot",
                                    "{\"ok\":false,\"error\":\"capture failed " + errorCode + "\"}");
                        }
                    });
        } catch (Exception e) {
            Log.e(TAG, "screenshot failed", e);
            emit("common:screenshot", "{\"ok\":false,\"error\":\"capture failed\"}");
        }
    }
}
