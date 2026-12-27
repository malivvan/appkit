package com.malivvan.appkit;

import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.os.Build;

import androidx.core.app.NotificationCompat;

import com.google.firebase.messaging.FirebaseMessagingService;
import com.google.firebase.messaging.RemoteMessage;

import org.json.JSONObject;

/**
 * Opt-in Firebase Cloud Messaging service (enabled by the `push: { fcm: true }`
 * appkit.yml section). Stores the registration token for Android.PushToken(),
 * posts a local notification when a message carries a notification block, and
 * forwards every payload to Go/JS as the "common:push" event:
 * {"type":"token","token":"..."} on token refresh and
 * {"type":"message","id":...,"from":...,"data":{...},"notification":{...}}.
 */
public class AppkitPushService extends FirebaseMessagingService {
    private static final String PREFS = "appkit_push";
    private static final String KEY_TOKEN = "token";
    private static final String CHANNEL_ID = "appkit_push";

    @Override
    public void onNewToken(String token) {
        super.onNewToken(token);
        try {
            getSharedPreferences(PREFS, MODE_PRIVATE).edit().putString(KEY_TOKEN, token).apply();
        } catch (Exception ignored) {
        }
        try {
            JSONObject o = new JSONObject();
            o.put("type", "token");
            o.put("token", token);
            AppkitBridge.emitPushEvent(o.toString());
        } catch (Exception ignored) {
        }
    }

    @Override
    public void onMessageReceived(RemoteMessage message) {
        super.onMessageReceived(message);
        try {
            JSONObject o = new JSONObject();
            o.put("type", "message");
            if (message.getMessageId() != null) o.put("id", message.getMessageId());
            if (message.getFrom() != null) o.put("from", message.getFrom());
            if (!message.getData().isEmpty()) o.put("data", new JSONObject(message.getData()));
            RemoteMessage.Notification n = message.getNotification();
            if (n != null) {
                JSONObject no = new JSONObject();
                if (n.getTitle() != null) no.put("title", n.getTitle());
                if (n.getBody() != null) no.put("body", n.getBody());
                o.put("notification", no);
                postNotification(n.getTitle(), n.getBody());
            }
            AppkitBridge.emitPushEvent(o.toString());
        } catch (Exception ignored) {
        }
    }

    private void postNotification(String title, String body) {
        try {
            String t = title != null ? title : "Notification";
            String b = body != null ? body : "";
            NotificationManager nm =
                    (NotificationManager) getSystemService(Context.NOTIFICATION_SERVICE);
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                nm.createNotificationChannel(new NotificationChannel(
                        CHANNEL_ID, "Push", NotificationManager.IMPORTANCE_DEFAULT));
            }
            PendingIntent pi = null;
            Intent launch = getPackageManager().getLaunchIntentForPackage(getPackageName());
            if (launch != null) {
                int flags = PendingIntent.FLAG_UPDATE_CURRENT;
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                    flags |= PendingIntent.FLAG_IMMUTABLE;
                } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
                    flags |= PendingIntent.FLAG_IMMUTABLE;
                }
                pi = PendingIntent.getActivity(this, 0, launch, flags);
            }
            NotificationCompat.Builder nb = new NotificationCompat.Builder(this, CHANNEL_ID)
                    .setSmallIcon(android.R.drawable.ic_dialog_info)
                    .setContentTitle(t)
                    .setContentText(b)
                    .setAutoCancel(true);
            if (pi != null) nb.setContentIntent(pi);
            nm.notify((int) (System.currentTimeMillis() & 0x0fffffff), nb.build());
        } catch (Exception ignored) {
        }
    }
}
