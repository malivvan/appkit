package com.malivvan.appkit;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.os.Build;
import android.util.Log;

import androidx.core.content.ContextCompat;

/**
 * Starts the keep-alive foreground service after a device boot if the app had
 * previously enabled keep-alive (the AppkitForegroundService records this in
 * shared preferences). Requires RECEIVE_BOOT_COMPLETED.
 */
public class AppkitBootReceiver extends BroadcastReceiver {
    private static final String TAG = "AppkitBoot";

    @Override
    public void onReceive(Context context, Intent intent) {
        if (intent == null || !Intent.ACTION_BOOT_COMPLETED.equals(intent.getAction())) {
            return;
        }
        try {
            SharedPreferences prefs = context.getSharedPreferences("appkit_secure", Context.MODE_PRIVATE);
            if (!prefs.getBoolean("keepalive", false)) {
                return;
            }
            Intent svc = new Intent(context, AppkitForegroundService.class);
            svc.setAction(AppkitForegroundService.ACTION_START);
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                ContextCompat.startForegroundService(context, svc);
            } else {
                context.startService(svc);
            }
        } catch (Exception e) {
            Log.e(TAG, "failed to start keep-alive service on boot", e);
        }
    }
}
