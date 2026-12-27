package com.malivvan.appkit;

import android.app.admin.DeviceAdminReceiver;
import android.content.Context;
import android.content.Intent;
import android.os.UserHandle;

/**
 * Opt-in device administration (enabled by the `device_admin` permission key).
 * Forwards admin lifecycle events to Go; lock/wipe/password policy are driven
 * through AppkitBridge + DevicePolicyManager.
 */
public class AppkitDeviceAdminReceiver extends DeviceAdminReceiver {
    @Override
    public void onEnabled(Context context, Intent intent) {
        super.onEnabled(context, intent);
        AppkitServiceEvents.emit("android:deviceAdminEnabled", "{\"enabled\":true}");
    }

    @Override
    public void onDisabled(Context context, Intent intent) {
        super.onDisabled(context, intent);
        AppkitServiceEvents.emit("android:deviceAdminDisabled", "{\"enabled\":false}");
    }

    @Override
    public void onPasswordChanged(Context context, Intent intent, UserHandle user) {
        super.onPasswordChanged(context, intent, user);
        AppkitServiceEvents.emit("android:deviceAdminPasswordChanged", "{}");
    }

    @Override
    public void onPasswordFailed(Context context, Intent intent, UserHandle user) {
        super.onPasswordFailed(context, intent, user);
        AppkitServiceEvents.emit("android:deviceAdminPasswordChanged", "{\"failed\":true}");
    }
}
