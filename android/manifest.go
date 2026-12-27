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

// biometricPermissionRemoval strips the manifests permissions contributed by
// the androidx.biometric dependency unless the app opts into "biometric".
const biometricPermissionRemoval = `    <!-- androidx.biometric contributes these permissions; strip them unless requested. -->
    <uses-permission android:name="android.permission.USE_BIOMETRIC" tools:node="remove" />
    <uses-permission android:name="android.permission.USE_FINGERPRINT" tools:node="remove" />`

// manifestConditionals returns template placeholder replacements for the
// optional manifest blocks. Everything defaults to empty so a minimal app
// (appkit init + appkit build) declares no sensitive components.
func manifestConditionals(cfg *Config) map[string]string {
	out := map[string]string{
		"{{PERMISSION_REMOVALS}}":   "",
		"{{FOREGROUND_SERVICE}}":    "",
		"{{BOOT_RECEIVER}}":         "",
		"{{ACCESSIBILITY_SERVICE}}": "",
		"{{PUSH_SERVICE}}":          "",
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
	return out
}
