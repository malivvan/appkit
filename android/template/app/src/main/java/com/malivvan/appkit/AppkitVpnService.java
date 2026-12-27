package com.malivvan.appkit;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.net.VpnService;
import android.os.Build;
import android.os.ParcelFileDescriptor;
import android.util.Log;

import androidx.core.app.NotificationCompat;

import org.json.JSONArray;
import org.json.JSONObject;

/**
 * Opt-in VPN tunnel (enabled by the `vpn` permission key). A thin VpnService
 * that builds the tunnel from config JSON and hands the established TUN file
 * descriptor to Go via {@code nativeVpnEstablished}; the developer's Go code
 * owns the actual packet processing (Android.VPNFile).
 */
public class AppkitVpnService extends VpnService {
    private static final String TAG = "AppkitVpn";
    private static final String CHANNEL_ID = "appkit_vpn";
    private static final int NOTIFICATION_ID = 0x57A3; // "WA3"
    public static final String ACTION_START = "com.malivvan.appkit.VPN_START";

    private static volatile AppkitVpnService instance;
    public static volatile String pendingConfig;
    private static volatile String stateJson = "{\"connected\":false}";

    static {
        try {
            System.loadLibrary("appkit");
        } catch (Throwable ignored) {
        }
    }

    private static native void nativeVpnEstablished(int fd);

    public static boolean isRunning() {
        return instance != null;
    }

    public static String getState() {
        return stateJson;
    }

    /** Launch the tunnel service with the given config JSON. */
    public static void start(Context context, String configJson) {
        pendingConfig = configJson;
        try {
            Intent i = new Intent(context, AppkitVpnService.class);
            i.setAction(ACTION_START);
            // A regular started service (not a foreground service): the system
            // keeps a VpnService process alive while the tunnel is established,
            // and this avoids the API 34 foreground-service-type requirement.
            context.startService(i);
        } catch (Exception e) {
            Log.e(TAG, "start failed", e);
        }
    }

    /** Tear down the tunnel. */
    public static void stop(Context context) {
        try {
            context.stopService(new Intent(context, AppkitVpnService.class));
        } catch (Exception ignored) {
        }
        AppkitVpnService svc = instance;
        if (svc != null) svc.stopSelf();
    }

    private static void emitState() {
        AppkitServiceEvents.emit("android:vpnState", stateJson);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        String config = pendingConfig != null ? pendingConfig : "{}";
        try {
            JSONObject o = new JSONObject(config);
            Builder b = new Builder();
            b.setSession(o.optString("name", "appkit"));
            applyCidrs(o.optJSONArray("addresses"), b, true);
            applyCidrs(o.optJSONArray("routes"), b, false);
            JSONArray dns = o.optJSONArray("dns");
            if (dns != null) {
                for (int i = 0; i < dns.length(); i++) {
                    String d = dns.optString(i, "");
                    if (!d.isEmpty()) b.addDnsServer(d);
                }
            }
            int mtu = o.optInt("mtu", 0);
            if (mtu > 0) b.setMtu(mtu);
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && o.optBoolean("blocking", false)) {
                b.setBlocking(true);
            }
            applyPackages(o.optJSONArray("allowedPackages"), b, true);
            applyPackages(o.optJSONArray("disallowedPackages"), b, false);

            ParcelFileDescriptor pfd = b.establish();
            if (pfd == null) {
                stateJson = "{\"connected\":false,\"error\":\"establish returned null\"}";
                try { nativeVpnEstablished(-1); } catch (Throwable ignored) { }
                emitState();
                stopSelf();
                return START_NOT_STICKY;
            }
            instance = this;
            int fd = pfd.detachFd();
            stateJson = "{\"connected\":true}";
            try {
                nativeVpnEstablished(fd);
            } catch (Throwable t) {
                Log.e(TAG, "nativeVpnEstablished failed", t);
            }
            showNotification();
            emitState();
            return START_STICKY;
        } catch (Exception e) {
            Log.e(TAG, "onStartCommand failed", e);
            stateJson = "{\"connected\":false,\"error\":\"start failed\"}";
            try { nativeVpnEstablished(-1); } catch (Throwable ignored) { }
            emitState();
            stopSelf();
            return START_NOT_STICKY;
        }
    }

    private static void applyCidrs(JSONArray arr, Builder b, boolean isAddress) {
        if (arr == null) return;
        for (int i = 0; i < arr.length(); i++) {
            String cidr = arr.optString(i, "");
            if (cidr.isEmpty()) continue;
            String[] parts = cidr.split("/");
            try {
                String addr = parts[0];
                int prefix = parts.length > 1 ? Integer.parseInt(parts[1]) : 32;
                if (isAddress) b.addAddress(addr, prefix);
                else b.addRoute(addr, prefix);
            } catch (Exception ignored) {
            }
        }
    }

    private static void applyPackages(JSONArray arr, Builder b, boolean allowed) {
        if (arr == null) return;
        for (int i = 0; i < arr.length(); i++) {
            String pkg = arr.optString(i, "");
            if (pkg.isEmpty()) continue;
            try {
                if (allowed) b.addAllowedApplication(pkg);
                else b.addDisallowedApplication(pkg);
            } catch (Exception ignored) {
            }
        }
    }

    private void showNotification() {
        try {
            NotificationManager nm = (NotificationManager) getSystemService(NOTIFICATION_SERVICE);
            if (nm == null) return;
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                NotificationChannel ch = new NotificationChannel(
                        CHANNEL_ID, "VPN", NotificationManager.IMPORTANCE_LOW);
                nm.createNotificationChannel(ch);
            }
            PendingIntent contentIntent = null;
            Intent launch = getPackageManager().getLaunchIntentForPackage(getPackageName());
            if (launch != null) {
                int piFlags = Build.VERSION.SDK_INT >= Build.VERSION_CODES.M
                        ? PendingIntent.FLAG_IMMUTABLE : 0;
                contentIntent = PendingIntent.getActivity(this, 0, launch, piFlags);
            }
            Notification n = new NotificationCompat.Builder(this, CHANNEL_ID)
                    .setSmallIcon(android.R.drawable.ic_lock_lock)
                    .setContentTitle("Appkit VPN")
                    .setContentText("VPN tunnel active")
                    .setOngoing(true)
                    .setContentIntent(contentIntent)
                    .build();
            nm.notify(NOTIFICATION_ID, n);
        } catch (Exception e) {
            Log.e(TAG, "showNotification failed", e);
        }
    }

    @Override
    public void onDestroy() {
        instance = null;
        stateJson = "{\"connected\":false}";
        try { nativeVpnEstablished(-1); } catch (Throwable ignored) { }
        try {
            NotificationManager nm = (NotificationManager) getSystemService(NOTIFICATION_SERVICE);
            if (nm != null) nm.cancel(NOTIFICATION_ID);
        } catch (Exception ignored) {
        }
        emitState();
        super.onDestroy();
    }

    @Override
    public void onRevoke() {
        // User (or the system) revoked VPN permission.
        instance = null;
        stateJson = "{\"connected\":false,\"error\":\"revoked\"}";
        try { nativeVpnEstablished(-1); } catch (Throwable ignored) { }
        emitState();
        try {
            stopSelf();
        } catch (Exception ignored) {
        }
    }
}
