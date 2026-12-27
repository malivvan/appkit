package com.malivvan.appkit;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

import org.json.JSONObject;

/**
 * Receives scheduled alarms armed by AppkitBridge.schedule and forwards them to
 * Go/JS as the "common:schedule" event: {"id":..., "payload":...}.
 */
public class AppkitAlarmReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null) return;
        try {
            JSONObject o = new JSONObject();
            o.put("id", intent.getIntExtra(AppkitBridge.EXTRA_SCHEDULE_ID, -1));
            String payload = intent.getStringExtra(AppkitBridge.EXTRA_SCHEDULE_PAYLOAD);
            if (payload != null) o.put("payload", payload);
            AppkitBridge.emitScheduleEvent(o.toString());
        } catch (Exception ignored) {
        }
    }
}
