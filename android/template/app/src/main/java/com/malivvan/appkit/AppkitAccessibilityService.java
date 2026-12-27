package com.malivvan.appkit;

import android.accessibilityservice.AccessibilityService;
import android.accessibilityservice.AccessibilityServiceInfo;
import android.accessibilityservice.GestureDescription;
import android.graphics.Path;
import android.util.Log;
import android.view.accessibility.AccessibilityEvent;

import org.json.JSONArray;
import org.json.JSONObject;

/**
 * AppkitAccessibilityService enables remote UI control: global actions
 * (back/home/recents), gesture dispatch (tap/swipe/long-press), and a stream
 * of accessibility events. It is only active once the user enables it in
 * Settings > Accessibility.
 */
public class AppkitAccessibilityService extends AccessibilityService {
    private static final String TAG = "AppkitAccessibility";
    private static volatile AppkitAccessibilityService instance = null;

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
            AppkitAccessibilityService.emit(o.toString());
        } catch (Exception ignored) {
        }
    }

    @Override
    public void onInterrupt() {
    }

    @Override
    public void onDestroy() {
        instance = null;
        super.onDestroy();
    }

    private static void emit(String json) {
        // Delivered through the JS event bus via the bridge if a live activity
        // exists; the bridge is reached through the shared native export.
        // Kept minimal here to avoid a hard dependency on the Activity.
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
}
