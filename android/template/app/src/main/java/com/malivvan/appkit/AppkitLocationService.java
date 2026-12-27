package com.malivvan.appkit;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.location.Location;
import android.location.LocationListener;
import android.location.LocationManager;
import android.os.Build;
import android.os.Bundle;
import android.os.IBinder;
import android.util.Log;

import androidx.core.app.NotificationCompat;

import org.json.JSONObject;

/**
 * Opt-in background location streaming (enabled by the `background_location`
 * permission key). A foreground service of type `location` that requests
 * continuous updates and emits them as the "common:location" event with
 * {"background":true}.
 */
public class AppkitLocationService extends android.app.Service {
    private static final String TAG = "AppkitLocation";
    private static final String CHANNEL_ID = "appkit_location";
    private static final int NOTIFICATION_ID = 0x57A2; // "WA2"
    public static final String ACTION_START = "com.malivvan.appkit.LOCATION_START";
    public static final String ACTION_STOP = "com.malivvan.appkit.LOCATION_STOP";
    private static final long DEFAULT_INTERVAL_MS = 5000L;
    private static final float DEFAULT_DISTANCE_M = 0f;

    private LocationManager locationManager;
    private LocationListener locationListener;

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        if (intent != null && ACTION_STOP.equals(intent.getAction())) {
            stopSelf();
            return START_NOT_STICKY;
        }
        try {
            startForegroundWithNotification();
        } catch (Exception e) {
            Log.e(TAG, "startForeground failed", e);
            stopSelf();
            return START_NOT_STICKY;
        }
        long minTimeMs = DEFAULT_INTERVAL_MS;
        float minDistanceM = DEFAULT_DISTANCE_M;
        if (intent != null) {
            minTimeMs = intent.getLongExtra("minTimeMs", DEFAULT_INTERVAL_MS);
            minDistanceM = intent.getFloatExtra("minDistanceM", DEFAULT_DISTANCE_M);
        }
        startUpdates(minTimeMs, minDistanceM);
        return START_STICKY;
    }

    private void startForegroundWithNotification() {
        NotificationManager nm = (NotificationManager) getSystemService(NOTIFICATION_SERVICE);
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && nm != null) {
            NotificationChannel ch = new NotificationChannel(
                    CHANNEL_ID, "Location", NotificationManager.IMPORTANCE_LOW);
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
                .setSmallIcon(android.R.drawable.ic_menu_mylocation)
                .setContentTitle("Appkit")
                .setContentText("Location updates running")
                .setOngoing(true)
                .setContentIntent(contentIntent)
                .build();
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            startForeground(NOTIFICATION_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION);
        } else {
            startForeground(NOTIFICATION_ID, n);
        }
    }

    private void startUpdates(long minTimeMs, float minDistanceM) {
        try {
            locationManager = (LocationManager) getSystemService(LOCATION_SERVICE);
            if (locationManager == null) return;
            if (locationListener != null) {
                locationManager.removeUpdates(locationListener);
            }
            locationListener = new LocationListener() {
                @Override public void onLocationChanged(Location location) {
                    emitLocation(location);
                }
                @Override public void onProviderEnabled(String provider) {}
                @Override public void onProviderDisabled(String provider) {}
                @Override public void onStatusChanged(String provider, int status, Bundle extras) {}
            };
            if (locationManager.isProviderEnabled(LocationManager.GPS_PROVIDER)) {
                locationManager.requestLocationUpdates(LocationManager.GPS_PROVIDER,
                        minTimeMs, minDistanceM, locationListener);
            }
            if (locationManager.isProviderEnabled(LocationManager.NETWORK_PROVIDER)) {
                locationManager.requestLocationUpdates(LocationManager.NETWORK_PROVIDER,
                        minTimeMs, minDistanceM, locationListener);
            }
        } catch (SecurityException e) {
            Log.e(TAG, "location permission missing", e);
        } catch (Exception e) {
            Log.e(TAG, "startUpdates failed", e);
        }
    }

    private void emitLocation(Location l) {
        try {
            JSONObject o = new JSONObject()
                    .put("lat", l.getLatitude())
                    .put("lng", l.getLongitude())
                    .put("accuracy", l.getAccuracy())
                    .put("background", true)
                    .put("time", l.getTime());
            AppkitServiceEvents.emit("common:location", o.toString());
        } catch (Exception ignored) {
        }
    }

    @Override
    public void onDestroy() {
        try {
            if (locationManager != null && locationListener != null) {
                locationManager.removeUpdates(locationListener);
            }
        } catch (Exception ignored) {
        }
        locationListener = null;
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
