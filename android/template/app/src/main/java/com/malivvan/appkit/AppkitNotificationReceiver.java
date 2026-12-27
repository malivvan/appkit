package com.malivvan.appkit;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.os.Bundle;

import androidx.core.app.RemoteInput;

import org.json.JSONObject;

/**
 * Receives notification action taps and inline replies and forwards them to Go
 * as the "common:notificationAction" event:
 * {"id":..., "action":"...", "reply":"..."} (reply present for RemoteInput).
 */
public class AppkitNotificationReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null) return;
        try {
            JSONObject o = new JSONObject();
            o.put("id", intent.getIntExtra(AppkitBridge.EXTRA_NOTIF_ID, -1));
            String action = intent.getStringExtra(AppkitBridge.EXTRA_NOTIF_ACTION);
            if (action != null) o.put("action", action);
            String reply = replyText(intent);
            if (reply != null) {
                o.put("action", "reply");
                o.put("reply", reply);
            }
            AppkitBridge.emitNotificationEvent(o.toString());
        } catch (Exception ignored) {
        }
    }

    private String replyText(Intent intent) {
        Bundle remoteInput = RemoteInput.getResultsFromIntent(intent);
        if (remoteInput == null) return null;
        CharSequence cs = remoteInput.getCharSequence(AppkitBridge.REPLY_KEY);
        return cs != null ? cs.toString() : null;
    }
}
