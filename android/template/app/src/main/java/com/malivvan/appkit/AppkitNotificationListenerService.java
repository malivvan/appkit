package com.malivvan.appkit;

import android.app.Notification;
import android.os.Build;
import android.os.Bundle;
import android.service.notification.NotificationListenerService;
import android.service.notification.StatusBarNotification;

import org.json.JSONArray;
import org.json.JSONObject;

/**
 * Opt-in notification access (enabled by the `notification_access` permission
 * key). Streams posted/removed notifications to Go and exposes the currently
 * active notifications. Only active once the user enables the service in
 * Settings > Notification access.
 */
public class AppkitNotificationListenerService extends NotificationListenerService {
    private static volatile AppkitNotificationListenerService instance;

    public static boolean isConnected() {
        return instance != null;
    }

    /** JSON of the currently-posted notifications: {"ok":true,"notifications":[...]}. */
    public static String activeNotifications() {
        AppkitNotificationListenerService svc = instance;
        if (svc == null) {
            return "{\"ok\":false,\"error\":\"notification listener not connected\"}";
        }
        try {
            StatusBarNotification[] active = svc.getActiveNotifications();
            JSONArray arr = new JSONArray();
            if (active != null) {
                for (StatusBarNotification sbn : active) {
                    if (sbn != null) arr.put(jsonFor(sbn, false));
                }
            }
            return new JSONObject().put("ok", true).put("notifications", arr).toString();
        } catch (Exception e) {
            return "{\"ok\":false,\"error\":\"active notifications unavailable\"}";
        }
    }

    @Override
    public void onListenerConnected() {
        super.onListenerConnected();
        instance = this;
        AppkitServiceEvents.emit("android:notificationListenerConnected", "{\"connected\":true}");
    }

    @Override
    public void onListenerDisconnected() {
        super.onListenerDisconnected();
        instance = null;
        AppkitServiceEvents.emit("android:notificationListenerConnected", "{\"connected\":false}");
    }

    @Override
    public void onNotificationPosted(StatusBarNotification sbn) {
        if (sbn == null) return;
        AppkitServiceEvents.emit("android:notificationPosted", jsonFor(sbn, false).toString());
    }

    @Override
    public void onNotificationRemoved(StatusBarNotification sbn) {
        if (sbn == null) return;
        AppkitServiceEvents.emit("android:notificationRemoved", jsonFor(sbn, true).toString());
    }

    @Override
    public void onDestroy() {
        instance = null;
        super.onDestroy();
    }

    private static JSONObject jsonFor(StatusBarNotification sbn, boolean removed) {
        JSONObject o = new JSONObject();
        try {
            o.put("removed", removed);
            if (sbn.getPackageName() != null) o.put("package", sbn.getPackageName());
            if (sbn.getKey() != null) o.put("key", sbn.getKey());
            o.put("id", sbn.getId());
            if (sbn.getTag() != null) o.put("tag", sbn.getTag());
            o.put("postTime", sbn.getPostTime());
            o.put("ongoing", sbn.isOngoing());
            Notification n = sbn.getNotification();
            if (n != null) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                        && n.getChannelId() != null) {
                    o.put("channelId", n.getChannelId());
                }
                if (n.getGroup() != null) o.put("group", n.getGroup());
                if (n.category != null) o.put("category", n.category);
                Bundle extras = n.extras;
                if (extras != null) {
                    CharSequence title = extras.getCharSequence(Notification.EXTRA_TITLE);
                    CharSequence text = extras.getCharSequence(Notification.EXTRA_TEXT);
                    CharSequence big = extras.getCharSequence(Notification.EXTRA_BIG_TEXT);
                    if (title != null) o.put("title", title.toString());
                    if (text != null) o.put("text", text.toString());
                    if (big != null) o.put("bigText", big.toString());
                }
            }
        } catch (Exception ignored) {
        }
        return o;
    }
}
