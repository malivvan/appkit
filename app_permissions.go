// This file owns appkit's Android permission permissionCatalog: the canonical permission
// keys that appear in appkit.yml, the AndroidManifest entries they AndroidPermissionExpand to,
// and the XML the build pipeline injects. It is shared by the runtime
// (Android.CheckPermission/RequestPermission) and the Android build tool.

package appkit

import (
	"fmt"
	"sort"
	"strings"
)

// AndroidPermissionProtection is the Android protection level of a permission.
type AndroidPermissionProtection string

const (
	AndroidPermissionNormal    AndroidPermissionProtection = "normal"
	AndroidPermissionDangerous AndroidPermissionProtection = "dangerous"
	AndroidPermissionSignature AndroidPermissionProtection = "signature"
	AndroidPermissionSpecial   AndroidPermissionProtection = "special"
)

// AndroidPermissionEntry is one <uses-permission> line in AndroidManifest.xml.
type AndroidPermissionEntry struct {
	Name      string // e.g. "android.permission.CAMERA"
	MaxAPI    int    // emit android:maxSdkVersion="N" when > 0
	Protected bool   // needs tools:ignore="ProtectedPermissions" (signature perms)
}

// AndroidPermission is one permissionCatalog permEntry.
type AndroidPermission struct {
	Key        string
	Manifest   []string                 // plain permission names (without the android.permission. prefix stripped)
	Entries    []AndroidPermissionEntry // per-permEntry attributes for manifest generation
	Protection AndroidPermissionProtection
	Runtime    bool   // requires a runtime request (dangerous)
	Feature    string // optional <uses-feature> name (e.g. "android.hardware.camera")
	Notes      string
}

const permPkg = "android.permission."

func permEntry(name string) AndroidPermissionEntry {
	return AndroidPermissionEntry{Name: permPkg + name}
}

// permissionCatalog is the authoritative permission set. Keys are stable and appear in
// appkit.yml; they are the only values `appkit perm` accepts.
var permissionCatalog = []AndroidPermission{
	{
		Key: "location", Manifest: []string{"ACCESS_FINE_LOCATION", "ACCESS_COARSE_LOCATION"},
		Entries:    []AndroidPermissionEntry{permEntry("ACCESS_FINE_LOCATION"), permEntry("ACCESS_COARSE_LOCATION")},
		Protection: AndroidPermissionDangerous, Runtime: true, Feature: "android.hardware.location.gps",
		Notes: "Used by Android.GetLocation; request both on first use.",
	},
	{
		Key: "camera", Manifest: []string{"CAMERA"},
		Entries:    []AndroidPermissionEntry{permEntry("CAMERA")},
		Protection: AndroidPermissionDangerous, Runtime: true, Feature: "android.hardware.camera",
		Notes: "Native capture plus in-page getUserMedia via onPermissionRequest.",
	},
	{
		Key: "microphone", Manifest: []string{"RECORD_AUDIO"},
		Entries:    []AndroidPermissionEntry{permEntry("RECORD_AUDIO")},
		Protection: AndroidPermissionDangerous, Runtime: true, Feature: "android.hardware.microphone",
		Notes: "Granted to the WebView for getUserMedia (audio capture).",
	},
	{
		Key: "contacts", Manifest: []string{"READ_CONTACTS", "WRITE_CONTACTS", "GET_ACCOUNTS"},
		Entries:    []AndroidPermissionEntry{permEntry("READ_CONTACTS"), permEntry("WRITE_CONTACTS"), permEntry("GET_ACCOUNTS")},
		Protection: AndroidPermissionDangerous, Runtime: true,
		Notes: "Read via ContentResolver; accounts lookup.",
	},
	{
		Key: "storage", Manifest: []string{"READ_EXTERNAL_STORAGE", "WRITE_EXTERNAL_STORAGE", "READ_MEDIA_IMAGES", "READ_MEDIA_VIDEO", "READ_MEDIA_AUDIO"},
		Entries: []AndroidPermissionEntry{
			{Name: permPkg + "READ_EXTERNAL_STORAGE", MaxAPI: 32},
			{Name: permPkg + "WRITE_EXTERNAL_STORAGE", MaxAPI: 32},
			permEntry("READ_MEDIA_IMAGES"), permEntry("READ_MEDIA_VIDEO"), permEntry("READ_MEDIA_AUDIO"),
		},
		Protection: AndroidPermissionDangerous, Runtime: true,
		Notes: "Legacy pair capped at API 32; media permissions apply on API 33+.",
	},
	{
		Key: "storage_all_files", Manifest: []string{"MANAGE_EXTERNAL_STORAGE"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "MANAGE_EXTERNAL_STORAGE", Protected: true}},
		Protection: AndroidPermissionSpecial, Runtime: false,
		Notes: "All-files access via system Settings (Play-restricted); opt-in only.",
	},
	{
		Key: "sms", Manifest: []string{"SEND_SMS", "RECEIVE_SMS", "READ_SMS", "RECEIVE_WAP_PUSH", "RECEIVE_MMS"},
		Entries:    []AndroidPermissionEntry{permEntry("SEND_SMS"), permEntry("RECEIVE_SMS"), permEntry("READ_SMS"), permEntry("RECEIVE_WAP_PUSH"), permEntry("RECEIVE_MMS")},
		Protection: AndroidPermissionDangerous, Runtime: true, Feature: "android.hardware.telephony",
		Notes: "Send via SmsManager; read via Telephony.Sms.",
	},
	{
		Key: "call_log", Manifest: []string{"READ_CALL_LOG", "WRITE_CALL_LOG"},
		Entries:    []AndroidPermissionEntry{permEntry("READ_CALL_LOG"), permEntry("WRITE_CALL_LOG")},
		Protection: AndroidPermissionDangerous, Runtime: true, Feature: "android.hardware.telephony",
		Notes: "PROCESS_OUTGOING_CALLS is signature-level and intentionally excluded.",
	},
	{
		Key: "calendar", Manifest: []string{"READ_CALENDAR", "WRITE_CALENDAR"},
		Entries:    []AndroidPermissionEntry{permEntry("READ_CALENDAR"), permEntry("WRITE_CALENDAR")},
		Protection: AndroidPermissionDangerous, Runtime: true,
		Notes: "Via CalendarContract.",
	},
	{
		Key: "sensors", Manifest: []string{"BODY_SENSORS", "HIGH_SAMPLING_RATE_SENSORS", "ACTIVITY_RECOGNITION"},
		Entries: []AndroidPermissionEntry{
			permEntry("BODY_SENSORS"), permEntry("HIGH_SAMPLING_RATE_SENSORS"),
			{Name: permPkg + "ACTIVITY_RECOGNITION"},
		},
		Protection: AndroidPermissionDangerous, Runtime: true, Feature: "android.hardware.sensor.accelerometer",
		Notes: "Accelerometer/proximity need no permission; these cover health/sampling extras.",
	},
	{
		Key: "accessibility", Manifest: []string{"BIND_ACCESSIBILITY_SERVICE"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "BIND_ACCESSIBILITY_SERVICE", Protected: true}},
		Protection: AndroidPermissionSignature, Runtime: false,
		Notes: "AndroidPermissionSignature permission; enabled manually in Settings > Accessibility.",
	},
	{
		Key: "internet", Manifest: []string{"INTERNET"},
		Entries:    []AndroidPermissionEntry{permEntry("INTERNET")},
		Protection: AndroidPermissionNormal, Notes: "Required by the WebView; always present.",
	},
	{
		Key: "network_state", Manifest: []string{"ACCESS_NETWORK_STATE"},
		Entries:    []AndroidPermissionEntry{permEntry("ACCESS_NETWORK_STATE")},
		Protection: AndroidPermissionNormal, Notes: "Network connectivity/type events.",
	},
	{
		Key: "wifi_state", Manifest: []string{"ACCESS_WIFI_STATE"},
		Entries:    []AndroidPermissionEntry{permEntry("ACCESS_WIFI_STATE")},
		Protection: AndroidPermissionNormal, Notes: "Wi-Fi state queries.",
	},
	{
		Key: "vibrate", Manifest: []string{"VIBRATE"},
		Entries:    []AndroidPermissionEntry{permEntry("VIBRATE")},
		Protection: AndroidPermissionNormal, Notes: "Haptics and vibration.",
	},
	{
		Key: "wake_lock", Manifest: []string{"WAKE_LOCK"},
		Entries:    []AndroidPermissionEntry{permEntry("WAKE_LOCK")},
		Protection: AndroidPermissionNormal, Notes: "Keep the process awake for background work.",
	},

	// --- Remote-control & keep-alive set ------------------------------------

	{
		Key: "notifications", Manifest: []string{"POST_NOTIFICATIONS"},
		Entries:    []AndroidPermissionEntry{permEntry("POST_NOTIFICATIONS")},
		Protection: AndroidPermissionDangerous, Runtime: true,
		Notes: "Android 13+ runtime permission for notifications/foreground-service prompt.",
	},
	{
		Key: "background_location",
		// A location-typed foreground service is required for background location
		// on Android 14+, so pull in the matching foreground-service permissions
		// alongside ACCESS_BACKGROUND_LOCATION (deduplicated with the
		// foreground_service key when both are enabled).
		Manifest: []string{"ACCESS_BACKGROUND_LOCATION", "FOREGROUND_SERVICE", "FOREGROUND_SERVICE_LOCATION"},
		Entries: []AndroidPermissionEntry{
			permEntry("ACCESS_BACKGROUND_LOCATION"),
			permEntry("FOREGROUND_SERVICE"),
			permEntry("FOREGROUND_SERVICE_LOCATION"),
		},
		Protection: AndroidPermissionDangerous, Runtime: true,
		Notes: "API 29+ background location; request after foreground location is granted; needs a location-typed foreground service on API 34+.",
	},
	{
		Key:      "foreground_service",
		Manifest: []string{"FOREGROUND_SERVICE", "FOREGROUND_SERVICE_DATA_SYNC", "FOREGROUND_SERVICE_CONNECTED_DEVICE", "FOREGROUND_SERVICE_LOCATION", "FOREGROUND_SERVICE_MICROPHONE", "FOREGROUND_SERVICE_CAMERA", "FOREGROUND_SERVICE_PHONE_CALL"},
		Entries: []AndroidPermissionEntry{
			permEntry("FOREGROUND_SERVICE"), permEntry("FOREGROUND_SERVICE_DATA_SYNC"),
			permEntry("FOREGROUND_SERVICE_CONNECTED_DEVICE"), permEntry("FOREGROUND_SERVICE_LOCATION"),
			permEntry("FOREGROUND_SERVICE_MICROPHONE"), permEntry("FOREGROUND_SERVICE_CAMERA"),
			permEntry("FOREGROUND_SERVICE_PHONE_CALL"),
		},
		Protection: AndroidPermissionNormal, Notes: "Required for the keep-alive foreground service.",
	},
	{
		Key: "boot", Manifest: []string{"RECEIVE_BOOT_COMPLETED"},
		Entries:    []AndroidPermissionEntry{permEntry("RECEIVE_BOOT_COMPLETED")},
		Protection: AndroidPermissionNormal, Notes: "Auto-start the keep-alive service after device boot.",
	},
	{
		Key: "battery_optimization", Manifest: []string{"REQUEST_IGNORE_BATTERY_OPTIMIZATIONS"},
		Entries:    []AndroidPermissionEntry{permEntry("REQUEST_IGNORE_BATTERY_OPTIMIZATIONS")},
		Protection: AndroidPermissionNormal, Notes: "Ask the user to exempt the app from Doze (keep-alive).",
	},
	{
		Key: "overlay", Manifest: []string{"SYSTEM_ALERT_WINDOW"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "SYSTEM_ALERT_WINDOW", Protected: true}},
		Protection: AndroidPermissionSpecial, Runtime: false, Notes: "Draw over other apps; granted via system Settings.",
	},
	{
		Key:        "phone_state",
		Manifest:   []string{"READ_PHONE_STATE", "CALL_PHONE", "ANSWER_PHONE_CALLS", "READ_PHONE_NUMBERS"},
		Entries:    []AndroidPermissionEntry{permEntry("READ_PHONE_STATE"), permEntry("CALL_PHONE"), permEntry("ANSWER_PHONE_CALLS"), permEntry("READ_PHONE_NUMBERS")},
		Protection: AndroidPermissionDangerous, Runtime: true, Feature: "android.hardware.telephony",
		Notes: "Phone state and call control (remote control).",
	},
	{
		Key: "wifi_control", Manifest: []string{"CHANGE_WIFI_STATE", "NEARBY_WIFI_DEVICES"},
		Entries:    []AndroidPermissionEntry{permEntry("CHANGE_WIFI_STATE"), permEntry("NEARBY_WIFI_DEVICES")},
		Protection: AndroidPermissionDangerous, Runtime: true, Feature: "android.hardware.wifi",
		Notes: "Toggle Wi-Fi and list nearby devices (API 33+).",
	},
	{
		Key: "bluetooth", Manifest: []string{"BLUETOOTH_CONNECT", "BLUETOOTH_SCAN"},
		Entries:    []AndroidPermissionEntry{permEntry("BLUETOOTH_CONNECT"), permEntry("BLUETOOTH_SCAN")},
		Protection: AndroidPermissionDangerous, Runtime: true, Feature: "android.hardware.bluetooth",
		Notes: "API 31+ Bluetooth control.",
	},
	{
		Key: "device_admin", Manifest: []string{"BIND_DEVICE_ADMIN"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "BIND_DEVICE_ADMIN", Protected: true}},
		Protection: AndroidPermissionSignature, Runtime: false, Notes: "Device administration (lock/wipe); enabled in Settings.",
	},
	{
		Key: "usage_stats", Manifest: []string{"PACKAGE_USAGE_STATS"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "PACKAGE_USAGE_STATS", Protected: true}},
		Protection: AndroidPermissionSpecial, Runtime: false, Notes: "App usage stats; granted in Settings > Usage access.",
	},
	{
		Key: "packages", Manifest: []string{"QUERY_ALL_PACKAGES"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "QUERY_ALL_PACKAGES", Protected: true}},
		Protection: AndroidPermissionSpecial, Runtime: false, Notes: "List installed packages (Play-restricted).",
	},
	{
		Key: "screen_control", Manifest: []string{"DISABLE_KEYGUARD", "EXPAND_STATUS_BAR"},
		Entries:    []AndroidPermissionEntry{permEntry("DISABLE_KEYGUARD"), permEntry("EXPAND_STATUS_BAR")},
		Protection: AndroidPermissionNormal, Notes: "Keyguard and status-bar control for remote control.",
	},
	{
		Key: "exact_alarm", Manifest: []string{"SCHEDULE_EXACT_ALARM"},
		Entries:    []AndroidPermissionEntry{permEntry("SCHEDULE_EXACT_ALARM")},
		Protection: AndroidPermissionSpecial, Runtime: false, Notes: "Exact scheduling (API 31+); granted in Settings.",
	},
	{
		Key: "notification_policy", Manifest: []string{"ACCESS_NOTIFICATION_POLICY"},
		Entries:    []AndroidPermissionEntry{permEntry("ACCESS_NOTIFICATION_POLICY")},
		Protection: AndroidPermissionNormal, Notes: "Read/modify Do Not Disturb state.",
	},
	{
		Key: "system_settings", Manifest: []string{"WRITE_SETTINGS"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "WRITE_SETTINGS", Protected: true}},
		Protection: AndroidPermissionSpecial, Runtime: false, Notes: "Modify system settings; granted in Settings.",
	},
	{
		Key: "biometric", Manifest: []string{"USE_BIOMETRIC"},
		Entries:    []AndroidPermissionEntry{permEntry("USE_BIOMETRIC")},
		Protection: AndroidPermissionNormal, Notes: "Biometric prompt.",
	},
	{
		Key: "kill_background", Manifest: []string{"KILL_BACKGROUND_PROCESSES"},
		Entries:    []AndroidPermissionEntry{permEntry("KILL_BACKGROUND_PROCESSES")},
		Protection: AndroidPermissionNormal, Notes: "Stop background processes.",
	},

	// --- Special access & bound services ------------------------------------

	{
		Key: "vpn", Manifest: []string{"BIND_VPN_SERVICE"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "BIND_VPN_SERVICE", Protected: true}},
		Protection: AndroidPermissionSignature, Runtime: false,
		Notes: "Device VPN tunnel via VpnService; enabled by user consent at Android.StartVPN.",
	},
	{
		Key: "notification_access", Manifest: []string{"BIND_NOTIFICATION_LISTENER_SERVICE"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "BIND_NOTIFICATION_LISTENER_SERVICE", Protected: true}},
		Protection: AndroidPermissionSignature, Runtime: false,
		Notes: "Read/observe notifications; enabled in Settings > Notification access.",
	},
	{
		Key: "install_unknown_apps", Manifest: []string{"REQUEST_INSTALL_PACKAGES"},
		Entries:    []AndroidPermissionEntry{permEntry("REQUEST_INSTALL_PACKAGES")},
		Protection: AndroidPermissionNormal, Runtime: false,
		Notes: "Install APKs; granted via Settings > Install unknown apps (Special app access).",
	},
	{
		Key: "full_screen_intent", Manifest: []string{"USE_FULL_SCREEN_INTENT"},
		Entries:    []AndroidPermissionEntry{permEntry("USE_FULL_SCREEN_INTENT")},
		Protection: AndroidPermissionNormal, Runtime: false,
		Notes: "Launch a full-screen activity from a notification (Android 14+ restricted to calling/alarm apps).",
	},
	{
		Key: "call_screening", Manifest: []string{"BIND_SCREENING_SERVICE"},
		Entries:    []AndroidPermissionEntry{{Name: permPkg + "BIND_SCREENING_SERVICE", Protected: true}},
		Protection: AndroidPermissionSignature, Runtime: false,
		Notes: "CallScreeningService via the ROLE_CALL_SCREENING role (not the permission directly).",
	},
	{
		Key: "exact_alarm_install", Manifest: []string{"USE_EXACT_ALARM"},
		Entries:    []AndroidPermissionEntry{permEntry("USE_EXACT_ALARM")},
		Protection: AndroidPermissionNormal, Runtime: false,
		Notes: "Install-time exact-alarm grant (alarm-clock apps only; Play-restricted). Alternative to exact_alarm.",
	},
}

// permissionDefaultKeys are always emitted (the regular non-dangerous set).
var permissionDefaultKeys = []string{"internet", "network_state", "wifi_state", "vibrate", "wake_lock"}

var permissionsByKey = func() map[string]AndroidPermission {
	m := make(map[string]AndroidPermission, len(permissionCatalog))
	for _, p := range permissionCatalog {
		m[p.Key] = p
	}
	return m
}()

// AndroidPermissionCatalog returns every permission, sorted by key.
func AndroidPermissionCatalog() []AndroidPermission {
	out := append([]AndroidPermission(nil), permissionCatalog...)
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// AndroidPermissionLookup returns the permission for a canonical key.
func AndroidPermissionLookup(key string) (AndroidPermission, bool) {
	p, ok := permissionsByKey[key]
	return p, ok
}

// AndroidPermissionDefaultKeys returns the always-enabled regular permission keys.
func AndroidPermissionDefaultKeys() []string {
	return append([]string(nil), permissionDefaultKeys...)
}

// AndroidPermissionKnown reports whether key is a valid permissionCatalog key.
func AndroidPermissionKnown(key string) bool {
	_, ok := permissionsByKey[key]
	return ok
}

// AndroidPermissionNormalize validates and de-duplicates a permission list, preserving order.
// Unknown keys are an error so typos never silently drop a permission.
func AndroidPermissionNormalize(keys []string) ([]string, error) {
	seen := make(map[string]bool, len(keys))
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if !AndroidPermissionKnown(k) {
			return nil, fmt.Errorf("unknown permission %q (run `appkit perm list` for valid keys)", k)
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out, nil
}

// AndroidPermissionExpand resolves keys (always including the default set) into ordered,
// de-duplicated manifest entries.
func AndroidPermissionExpand(keys []string) ([]AndroidPermissionEntry, error) {
	norm, err := AndroidPermissionNormalize(keys)
	if err != nil {
		return nil, err
	}
	// Defaults first, then user keys in order.
	ordered := append(append([]string(nil), permissionDefaultKeys...), norm...)
	seen := make(map[string]bool)
	var entries []AndroidPermissionEntry
	for _, k := range ordered {
		p, ok := permissionsByKey[k]
		if !ok {
			continue
		}
		for _, e := range p.Entries {
			if seen[e.Name] {
				continue
			}
			seen[e.Name] = true
			entries = append(entries, e)
		}
	}
	return entries, nil
}

// AndroidPermissionUseXML renders the <uses-permission> block for a permission list.
func AndroidPermissionUseXML(keys []string) (string, error) {
	entries, err := AndroidPermissionExpand(keys)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, e := range entries {
		b.WriteString("    <uses-permission android:name=\"")
		b.WriteString(e.Name)
		b.WriteString("\"")
		if e.MaxAPI > 0 {
			fmt.Fprintf(&b, " android:maxSdkVersion=\"%d\"", e.MaxAPI)
		}
		if e.Protected {
			b.WriteString(" tools:ignore=\"ProtectedPermissions\"")
		}
		b.WriteString(" />\n")
	}
	return b.String(), nil
}

// AndroidPermissionUseFeaturesXML renders the <uses-feature android:required="false"> block for
// the optional hardware implied by the permission list. It returns "" when no
// feature is implied.
func AndroidPermissionUseFeaturesXML(keys []string) (string, error) {
	norm, err := AndroidPermissionNormalize(keys)
	if err != nil {
		return "", err
	}
	ordered := append(append([]string(nil), permissionDefaultKeys...), norm...)
	seen := make(map[string]bool)
	var feats []string
	for _, k := range ordered {
		p, ok := permissionsByKey[k]
		if !ok || p.Feature == "" || seen[p.Feature] {
			continue
		}
		seen[p.Feature] = true
		feats = append(feats, p.Feature)
	}
	if len(feats) == 0 {
		return "", nil
	}
	sort.Strings(feats)
	var b strings.Builder
	for _, f := range feats {
		b.WriteString("    <uses-feature android:name=\"")
		b.WriteString(f)
		b.WriteString("\" android:required=\"false\" />\n")
	}
	return b.String(), nil
}

// AndroidPermissionHas reports whether keys contains key (after normalization).
func AndroidPermissionHas(keys []string, key string) bool {
	for _, k := range keys {
		if k == key {
			return true
		}
	}
	return false
}

// AndroidPermissionAdd returns keys with key appended (if not already present). Unknown keys are
// rejected.
func AndroidPermissionAdd(keys []string, key string) ([]string, error) {
	if !AndroidPermissionKnown(key) {
		return nil, fmt.Errorf("unknown permission %q", key)
	}
	if AndroidPermissionHas(keys, key) {
		return keys, nil
	}
	return append(keys, key), nil
}

// AndroidPermissionRemove returns keys without key.
func AndroidPermissionRemove(keys []string, key string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if k != key {
			out = append(out, k)
		}
	}
	return out
}

// AndroidPermissionPreset is a named bundle of permission keys (used by `appkit perm
// add --preset <name>`).
type AndroidPermissionPreset struct {
	Name        string
	Description string
	Keys        []string
}

var presets = []AndroidPermissionPreset{
	{
		Name:        "keepalive",
		Description: "Keep the app alive in the background at all times (foreground service, boot, battery exemption, wake lock, notifications).",
		Keys: []string{
			"foreground_service", "boot", "battery_optimization", "wake_lock",
			"notifications", "screen_control",
		},
	},
	{
		Name:        "remote_control",
		Description: "Everything needed for full remote control of the phone over a reverse connection: accessibility UI automation, all sensors/inputs, messaging, calls, location, keep-alive.",
		Keys: []string{
			"accessibility", "notifications", "foreground_service", "boot",
			"battery_optimization", "overlay", "location", "background_location",
			"camera", "microphone", "contacts", "storage", "sms", "call_log",
			"calendar", "sensors", "phone_state", "wifi_control", "bluetooth",
			"device_admin", "usage_stats", "packages", "screen_control",
			"exact_alarm", "notification_policy", "system_settings", "biometric",
			"kill_background", "wake_lock",
			"vpn", "notification_access", "install_unknown_apps",
			"full_screen_intent", "call_screening", "storage_all_files",
			"exact_alarm_install",
		},
	},
}

// AndroidPermissionPresets returns all permission presets.
func AndroidPermissionPresets() []AndroidPermissionPreset {
	return append([]AndroidPermissionPreset(nil), presets...)
}

// AndroidPermissionLookupPreset returns a preset by name.
func AndroidPermissionLookupPreset(name string) (AndroidPermissionPreset, bool) {
	for _, p := range presets {
		if p.Name == name {
			return p, true
		}
	}
	return AndroidPermissionPreset{}, false
}

// AndroidPermissionExpandPreset returns the keys of a named preset.
func AndroidPermissionExpandPreset(name string) ([]string, error) {
	p, ok := AndroidPermissionLookupPreset(name)
	if !ok {
		return nil, fmt.Errorf("unknown preset %q", name)
	}
	return append([]string(nil), p.Keys...), nil
}
