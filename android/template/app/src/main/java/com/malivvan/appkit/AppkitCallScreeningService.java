package com.malivvan.appkit;

import android.os.Build;
import android.telecom.Call;
import android.telecom.CallScreeningService;
import android.util.Log;

import org.json.JSONObject;

/**
 * Opt-in call screening (enabled by the `call_screening` permission key and the
 * ROLE_CALL_SCREENING role). Each incoming call is described as JSON, passed to
 * Go synchronously for a decision ({"action":"allow|reject|silence|block"}), and
 * the resulting CallResponse is sent back to the platform.
 */
public class AppkitCallScreeningService extends CallScreeningService {
    private static final String TAG = "AppkitCallScreen";

    static {
        try {
            System.loadLibrary("appkit");
        } catch (Throwable ignored) {
        }
    }

    private static native String nativeScreenCall(String detailsJson);

    @Override
    public void onScreenCall(Call.Details details) {
        if (details == null) return;
        try {
            JSONObject o = new JSONObject();
            try {
                o.put("handle", details.getHandle() != null ? details.getHandle().toString() : "");
                o.put("direction", details.getCallDirection() == Call.Details.DIRECTION_INCOMING
                        ? "incoming" : "outgoing");
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
                    o.put("creationTime", details.getCreationTimeMillis());
                }
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    o.put("verificationStatus", details.getCallerNumberVerificationStatus());
                }
            } catch (Throwable ignored) {
            }
            String json = o.toString();
            AppkitServiceEvents.emit("android:callScreening", json);

            String resp = "{\"action\":\"allow\"}";
            try {
                String r = nativeScreenCall(json);
                if (r != null && !r.isEmpty()) resp = r;
            } catch (Throwable ignored) {
            }
            String action = "allow";
            try {
                action = new JSONObject(resp).optString("action", "allow");
            } catch (Throwable ignored) {
            }

            CallScreeningService.CallResponse.Builder b =
                    new CallScreeningService.CallResponse.Builder();
            switch (action) {
                case "reject":
                    b.setRejectCall(true);
                    break;
                case "silence":
                    b.setSilenceCall(true);
                    break;
                case "block":
                    b.setDisallowCall(true);
                    break;
                case "allow":
                default:
                    break;
            }
            respondToCall(details, b.build());
        } catch (Throwable t) {
            Log.e(TAG, "onScreenCall failed", t);
            try {
                // Never leave a call hanging: default to allow.
                respondToCall(details, new CallScreeningService.CallResponse.Builder().build());
            } catch (Throwable ignored) {
            }
        }
    }
}
