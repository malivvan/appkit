// This file renders the optional, permission-gated pieces of AndroidManifest.xml.
// Sensitive components must never be declared unconditionally: Google Play
// Protect blocks sideloaded APKs that declare an accessibility service,
// foreground service, boot receiver or injected permissions it considers
// sensitive ("App blocked to protect your device").

package android

import "strings"

// permissionKeyEnabled reports whether key is explicitly enabled in appkit.yml.
func permissionKeyEnabled(cfg *Config, key string) bool {
	for _, k := range cfg.Permissions {
		if strings.TrimSpace(k) == key {
			return true
		}
	}
	return false
}

const foregroundServiceDecl = `        <!-- Keep-alive foreground service (enabled by the foreground_service permission key). -->
        <service
            android:name=".AppkitForegroundService"
            android:exported="false"
            android:foregroundServiceType="dataSync" />`

const bootReceiverDecl = `        <!-- Auto-start keep-alive after boot when previously enabled (enabled by the boot permission key). -->
        <receiver
            android:name=".AppkitBootReceiver"
            android:exported="true"
            android:enabled="true">
            <intent-filter>
                <action android:name="android.intent.action.BOOT_COMPLETED" />
            </intent-filter>
        </receiver>`

const accessibilityServiceDecl = `        <!-- Remote UI control (enabled by the user in Settings > Accessibility; requires the accessibility permission key). -->
        <service
            android:name=".AppkitAccessibilityService"
            android:exported="false"
            android:permission="android.permission.BIND_ACCESSIBILITY_SERVICE">
            <intent-filter>
                <action android:name="android.accessibilityservice.AccessibilityService" />
            </intent-filter>
            <meta-data
                android:name="android.accessibilityservice"
                android:resource="@xml/accessibility_service_config" />
        </service>`

const pushServiceDecl = `        <!-- Firebase Cloud Messaging service (enabled by push.fcm in appkit.yml). -->
        <service
            android:name=".AppkitPushService"
            android:exported="false">
            <intent-filter>
                <action android:name="com.google.firebase.MESSAGING_EVENT" />
            </intent-filter>
        </service>`

const vpnServiceDecl = `        <!-- VPN tunnel (enabled by the vpn permission key). -->
        <service
            android:name=".AppkitVpnService"
            android:exported="false"
            android:permission="android.permission.BIND_VPN_SERVICE">
            <intent-filter>
                <action android:name="android.net.VpnService" />
            </intent-filter>
        </service>`

const notificationListenerServiceDecl = `        <!-- Notification access (enabled by the notification_access permission key). -->
        <service
            android:name=".AppkitNotificationListenerService"
            android:exported="false"
            android:permission="android.permission.BIND_NOTIFICATION_LISTENER_SERVICE">
            <intent-filter>
                <action android:name="android.service.notification.NotificationListenerService" />
            </intent-filter>
        </service>`

const deviceAdminReceiverDecl = `        <!-- Device administration (enabled by the device_admin permission key). -->
        <receiver
            android:name=".AppkitDeviceAdminReceiver"
            android:exported="true"
            android:permission="android.permission.BIND_DEVICE_ADMIN">
            <meta-data
                android:name="android.app.device_admin"
                android:resource="@xml/device_admin" />
            <intent-filter>
                <action android:name="android.app.action.DEVICE_ADMIN_ENABLED" />
            </intent-filter>
        </receiver>`

const callScreeningServiceDecl = `        <!-- Call screening (enabled by the call_screening permission key). -->
        <service
            android:name=".AppkitCallScreeningService"
            android:exported="true"
            android:permission="android.permission.BIND_SCREENING_SERVICE">
            <intent-filter>
                <action android:name="android.telecom.CallScreeningService" />
            </intent-filter>
        </service>`

const locationServiceDecl = `        <!-- Background location streaming (enabled by the background_location permission key). -->
        <service
            android:name=".AppkitLocationService"
            android:exported="false"
            android:foregroundServiceType="location" />`

// biometricPermissionRemoval strips the manifests permissions contributed by
// the androidx.biometric dependency unless the app opts into "biometric".
const biometricPermissionRemoval = `    <!-- androidx.biometric contributes these permissions; strip them unless requested. -->
    <uses-permission android:name="android.permission.USE_BIOMETRIC" tools:node="remove" />
    <uses-permission android:name="android.permission.USE_FINGERPRINT" tools:node="remove" />`

// fcmBridgeMethods is injected into AppkitBridge.java only when push.fcm is
// enabled, because it references the firebase-messaging classes that are absent
// from non-FCM builds (referencing them unconditionally would break compilation).
const fcmBridgeMethods = `    /** Subscribe to an FCM topic. Result arrives as the common:push topic event. */
    public void fcmSubscribe(final String topic) {
        mainHandler.post(() -> {
            try {
                com.google.firebase.messaging.FirebaseMessaging.getInstance()
                        .subscribeToTopic(topic)
                        .addOnCompleteListener(task -> {
                            try {
                                AppkitBridge.emitPushEvent(new JSONObject()
                                        .put("type", "topic")
                                        .put("op", "subscribe")
                                        .put("topic", topic)
                                        .put("ok", task.isSuccessful())
                                        .toString());
                            } catch (Exception ignored) {
                            }
                        });
            } catch (Exception e) {
                Log.e(TAG, "fcmSubscribe failed", e);
            }
        });
    }

    /** Unsubscribe from an FCM topic. */
    public void fcmUnsubscribe(final String topic) {
        mainHandler.post(() -> {
            try {
                com.google.firebase.messaging.FirebaseMessaging.getInstance()
                        .unsubscribeFromTopic(topic)
                        .addOnCompleteListener(task -> {
                            try {
                                AppkitBridge.emitPushEvent(new JSONObject()
                                        .put("type", "topic")
                                        .put("op", "unsubscribe")
                                        .put("topic", topic)
                                        .put("ok", task.isSuccessful())
                                        .toString());
                            } catch (Exception ignored) {
                            }
                        });
            } catch (Exception e) {
                Log.e(TAG, "fcmUnsubscribe failed", e);
            }
        });
    }

    /** Delete the current FCM registration token. */
    public void fcmDeleteToken() {
        mainHandler.post(() -> {
            try {
                com.google.firebase.messaging.FirebaseMessaging.getInstance()
                        .deleteToken()
                        .addOnCompleteListener(task -> {
                            try {
                                AppkitBridge.emitPushEvent(new JSONObject()
                                        .put("type", "tokenDeleted")
                                        .put("ok", task.isSuccessful())
                                        .toString());
                            } catch (Exception ignored) {
                            }
                        });
            } catch (Exception e) {
                Log.e(TAG, "fcmDeleteToken failed", e);
            }
        });
    }`

// manifestConditionals returns template placeholder replacements for the
// optional manifest blocks. Everything defaults to empty so a minimal app
// (appkit init + appkit build) declares no sensitive components.
func manifestConditionals(cfg *Config) map[string]string {
	out := map[string]string{
		"{{PERMISSION_REMOVALS}}":           "",
		"{{FOREGROUND_SERVICE}}":            "",
		"{{BOOT_RECEIVER}}":                 "",
		"{{ACCESSIBILITY_SERVICE}}":         "",
		"{{PUSH_SERVICE}}":                  "",
		"{{VPN_SERVICE}}":                   "",
		"{{NOTIFICATION_LISTENER_SERVICE}}": "",
		"{{DEVICE_ADMIN_RECEIVER}}":         "",
		"{{CALL_SCREENING_SERVICE}}":        "",
		"{{LOCATION_SERVICE}}":              "",
	}
	if !permissionKeyEnabled(cfg, "biometric") {
		out["{{PERMISSION_REMOVALS}}"] = biometricPermissionRemoval
	}
	if permissionKeyEnabled(cfg, "foreground_service") {
		out["{{FOREGROUND_SERVICE}}"] = foregroundServiceDecl
	}
	if permissionKeyEnabled(cfg, "boot") {
		out["{{BOOT_RECEIVER}}"] = bootReceiverDecl
	}
	if permissionKeyEnabled(cfg, "accessibility") {
		out["{{ACCESSIBILITY_SERVICE}}"] = accessibilityServiceDecl
	}
	if cfg.Push.FCM {
		out["{{PUSH_SERVICE}}"] = pushServiceDecl
	}
	if permissionKeyEnabled(cfg, "vpn") {
		out["{{VPN_SERVICE}}"] = vpnServiceDecl
	}
	if permissionKeyEnabled(cfg, "notification_access") {
		out["{{NOTIFICATION_LISTENER_SERVICE}}"] = notificationListenerServiceDecl
	}
	if permissionKeyEnabled(cfg, "device_admin") {
		out["{{DEVICE_ADMIN_RECEIVER}}"] = deviceAdminReceiverDecl
	}
	if permissionKeyEnabled(cfg, "call_screening") {
		out["{{CALL_SCREENING_SERVICE}}"] = callScreeningServiceDecl
	}
	if permissionKeyEnabled(cfg, "background_location") {
		out["{{LOCATION_SERVICE}}"] = locationServiceDecl
	}
	return out
}
