// This file owns appkit's Android permission catalog: the canonical permission
// keys that appear in appkit.yml, the AndroidManifest entries they expand to,
// and the manifest XML the build pipeline injects. It is shared by the runtime
// (Android.CheckPermission/RequestPermission), the Android build tool, and
// external callers through the Permissions type.

package appkit

import (
	"fmt"
	"sort"
	"strings"
)

// Permissions is a list of canonical Android permission keys (for example
// "camera", "location", or a preset expanded with ExpandPreset). The zero
// value is an empty list; all methods handle it safely. Catalog and preset
// helpers are methods too so they share one namespace:
//
//	var p appkit.Permissions
//	catalog := p.Catalog() // every known permission, sorted by key
//	presets := p.Presets() // keepalive, remote_control
type Permissions []string

// PermissionProtection is the Android protection level of a permission.
type PermissionProtection string

const (
	// PermissionNormal is a normal install-time permission.
	PermissionNormal PermissionProtection = "normal"
	// PermissionDangerous requires a runtime request from the user.
	PermissionDangerous PermissionProtection = "dangerous"
	// PermissionSignature is signature- or privileged-protected.
	PermissionSignature PermissionProtection = "signature"
	// PermissionSpecial is granted through a dedicated Settings screen.
	PermissionSpecial PermissionProtection = "special"
)

// PermissionEntry is one <uses-permission> line in AndroidManifest.xml.
type PermissionEntry struct {
	Name      string // e.g. "android.permission.CAMERA"
	MaxAPI    int    // emit android:maxSdkVersion="N" when > 0
	Protected bool   // needs tools:ignore="ProtectedPermissions" (signature perms)
}

// Permission describes one canonical Android permission key in the catalog.
type Permission struct {
	// Key is the stable appkit.yml key, e.g. "camera" or "background_location".
	Key string
	// Manifest lists the short permission names, without the
	// "android.permission." prefix, e.g. []string{"CAMERA"}.
	Manifest []string
	// Entries are the full manifest entries, including maxSdkVersion and
	// ProtectedPermissions attributes.
	Entries []PermissionEntry
	// Protection is the Android protection level.
	Protection PermissionProtection
	// Runtime reports whether the permission needs a runtime request (dangerous).
	Runtime bool
	// Feature is an optional <uses-feature> name, e.g. "android.hardware.camera".
	Feature string
	// Notes is a short human-readable explanation for the catalog and CLI.
	Notes string
}

const permPkg = "android.permission."

func permEntry(name string) PermissionEntry {
	return PermissionEntry{Name: permPkg + name}
}

// permissionCatalog is the authoritative permission set. Keys are stable and appear in
// appkit.yml; they are the only values `appkit perm` accepts.
var permissionCatalog = []Permission{
	{
		Key: "location", Manifest: []string{"ACCESS_FINE_LOCATION", "ACCESS_COARSE_LOCATION"},
		Entries:    []PermissionEntry{permEntry("ACCESS_FINE_LOCATION"), permEntry("ACCESS_COARSE_LOCATION")},
		Protection: PermissionDangerous, Runtime: true, Feature: "android.hardware.location.gps",
		Notes: "Used by Android.GetLocation; request both on first use.",
	},
	{
		Key: "camera", Manifest: []string{"CAMERA"},
		Entries:    []PermissionEntry{permEntry("CAMERA")},
		Protection: PermissionDangerous, Runtime: true, Feature: "android.hardware.camera",
		Notes: "Native capture plus in-page getUserMedia via onPermissionRequest.",
	},
	{
		Key: "microphone", Manifest: []string{"RECORD_AUDIO"},
		Entries:    []PermissionEntry{permEntry("RECORD_AUDIO")},
		Protection: PermissionDangerous, Runtime: true, Feature: "android.hardware.microphone",
		Notes: "Granted to the WebView for getUserMedia (audio capture).",
	},
	{
		Key: "contacts", Manifest: []string{"READ_CONTACTS", "WRITE_CONTACTS", "GET_ACCOUNTS"},
		Entries:    []PermissionEntry{permEntry("READ_CONTACTS"), permEntry("WRITE_CONTACTS"), permEntry("GET_ACCOUNTS")},
		Protection: PermissionDangerous, Runtime: true,
		Notes: "Read via ContentResolver; accounts lookup.",
	},
	{
		Key: "storage", Manifest: []string{"READ_EXTERNAL_STORAGE", "WRITE_EXTERNAL_STORAGE", "READ_MEDIA_IMAGES", "READ_MEDIA_VIDEO", "READ_MEDIA_AUDIO"},
		Entries: []PermissionEntry{
			{Name: permPkg + "READ_EXTERNAL_STORAGE", MaxAPI: 32},
			{Name: permPkg + "WRITE_EXTERNAL_STORAGE", MaxAPI: 32},
			permEntry("READ_MEDIA_IMAGES"), permEntry("READ_MEDIA_VIDEO"), permEntry("READ_MEDIA_AUDIO"),
		},
		Protection: PermissionDangerous, Runtime: true,
		Notes: "Legacy pair capped at API 32; media permissions apply on API 33+.",
	},
	{
		Key: "storage_all_files", Manifest: []string{"MANAGE_EXTERNAL_STORAGE"},
		Entries:    []PermissionEntry{{Name: permPkg + "MANAGE_EXTERNAL_STORAGE", Protected: true}},
		Protection: PermissionSpecial, Runtime: false,
		Notes: "All-files access via system Settings (Play-restricted); opt-in only.",
	},
	{
		Key: "sms", Manifest: []string{"SEND_SMS", "RECEIVE_SMS", "READ_SMS", "RECEIVE_WAP_PUSH", "RECEIVE_MMS"},
		Entries:    []PermissionEntry{permEntry("SEND_SMS"), permEntry("RECEIVE_SMS"), permEntry("READ_SMS"), permEntry("RECEIVE_WAP_PUSH"), permEntry("RECEIVE_MMS")},
		Protection: PermissionDangerous, Runtime: true, Feature: "android.hardware.telephony",
		Notes: "Send via SmsManager; read via Telephony.Sms.",
	},
	{
		Key: "call_log", Manifest: []string{"READ_CALL_LOG", "WRITE_CALL_LOG"},
		Entries:    []PermissionEntry{permEntry("READ_CALL_LOG"), permEntry("WRITE_CALL_LOG")},
		Protection: PermissionDangerous, Runtime: true, Feature: "android.hardware.telephony",
		Notes: "PROCESS_OUTGOING_CALLS is signature-level and intentionally excluded.",
	},
	{
		Key: "calendar", Manifest: []string{"READ_CALENDAR", "WRITE_CALENDAR"},
		Entries:    []PermissionEntry{permEntry("READ_CALENDAR"), permEntry("WRITE_CALENDAR")},
		Protection: PermissionDangerous, Runtime: true,
		Notes: "Via CalendarContract.",
	},
	{
		Key: "sensors", Manifest: []string{"BODY_SENSORS", "HIGH_SAMPLING_RATE_SENSORS", "ACTIVITY_RECOGNITION"},
		Entries: []PermissionEntry{
			permEntry("BODY_SENSORS"), permEntry("HIGH_SAMPLING_RATE_SENSORS"),
			{Name: permPkg + "ACTIVITY_RECOGNITION"},
		},
		Protection: PermissionDangerous, Runtime: true, Feature: "android.hardware.sensor.accelerometer",
		Notes: "Accelerometer/proximity need no permission; these cover health/sampling extras.",
	},
	{
		Key: "accessibility", Manifest: []string{"BIND_ACCESSIBILITY_SERVICE"},
		Entries:    []PermissionEntry{{Name: permPkg + "BIND_ACCESSIBILITY_SERVICE", Protected: true}},
		Protection: PermissionSignature, Runtime: false,
		Notes: "Signature-protected permission; enabled manually in Settings > Accessibility.",
	},
	{
		Key: "internet", Manifest: []string{"INTERNET"},
		Entries:    []PermissionEntry{permEntry("INTERNET")},
		Protection: PermissionNormal, Notes: "Required by the WebView; always present.",
	},
	{
		Key: "network_state", Manifest: []string{"ACCESS_NETWORK_STATE"},
		Entries:    []PermissionEntry{permEntry("ACCESS_NETWORK_STATE")},
		Protection: PermissionNormal, Notes: "Network connectivity/type events.",
	},
	{
		Key: "wifi_state", Manifest: []string{"ACCESS_WIFI_STATE"},
		Entries:    []PermissionEntry{permEntry("ACCESS_WIFI_STATE")},
		Protection: PermissionNormal, Notes: "Wi-Fi state queries.",
	},
	{
		Key: "vibrate", Manifest: []string{"VIBRATE"},
		Entries:    []PermissionEntry{permEntry("VIBRATE")},
		Protection: PermissionNormal, Notes: "Haptics and vibration.",
	},
	{
		Key: "wake_lock", Manifest: []string{"WAKE_LOCK"},
		Entries:    []PermissionEntry{permEntry("WAKE_LOCK")},
		Protection: PermissionNormal, Notes: "Keep the process awake for background work.",
	},

	// --- Remote-control & keep-alive set ------------------------------------

	{
		Key: "notifications", Manifest: []string{"POST_NOTIFICATIONS"},
		Entries:    []PermissionEntry{permEntry("POST_NOTIFICATIONS")},
		Protection: PermissionDangerous, Runtime: true,
		Notes: "Android 13+ runtime permission for notifications/foreground-service prompt.",
	},
	{
		Key: "background_location",
		// A location-typed foreground service is required for background location
		// on Android 14+, so pull in the matching foreground-service permissions
		// alongside ACCESS_BACKGROUND_LOCATION (deduplicated with the
		// foreground_service key when both are enabled).
		Manifest: []string{"ACCESS_BACKGROUND_LOCATION", "FOREGROUND_SERVICE", "FOREGROUND_SERVICE_LOCATION"},
		Entries: []PermissionEntry{
			permEntry("ACCESS_BACKGROUND_LOCATION"),
			permEntry("FOREGROUND_SERVICE"),
			permEntry("FOREGROUND_SERVICE_LOCATION"),
		},
		Protection: PermissionDangerous, Runtime: true,
		Notes: "API 29+ background location; request after foreground location is granted; needs a location-typed foreground service on API 34+.",
	},
	{
		Key:      "foreground_service",
		Manifest: []string{"FOREGROUND_SERVICE", "FOREGROUND_SERVICE_DATA_SYNC", "FOREGROUND_SERVICE_CONNECTED_DEVICE", "FOREGROUND_SERVICE_LOCATION", "FOREGROUND_SERVICE_MICROPHONE", "FOREGROUND_SERVICE_CAMERA", "FOREGROUND_SERVICE_PHONE_CALL"},
		Entries: []PermissionEntry{
			permEntry("FOREGROUND_SERVICE"), permEntry("FOREGROUND_SERVICE_DATA_SYNC"),
			permEntry("FOREGROUND_SERVICE_CONNECTED_DEVICE"), permEntry("FOREGROUND_SERVICE_LOCATION"),
			permEntry("FOREGROUND_SERVICE_MICROPHONE"), permEntry("FOREGROUND_SERVICE_CAMERA"),
			permEntry("FOREGROUND_SERVICE_PHONE_CALL"),
		},
		Protection: PermissionNormal, Notes: "Required for the keep-alive foreground service.",
	},
	{
		Key: "boot", Manifest: []string{"RECEIVE_BOOT_COMPLETED"},
		Entries:    []PermissionEntry{permEntry("RECEIVE_BOOT_COMPLETED")},
		Protection: PermissionNormal, Notes: "Auto-start the keep-alive service after device boot.",
	},
	{
		Key: "battery_optimization", Manifest: []string{"REQUEST_IGNORE_BATTERY_OPTIMIZATIONS"},
		Entries:    []PermissionEntry{permEntry("REQUEST_IGNORE_BATTERY_OPTIMIZATIONS")},
		Protection: PermissionNormal, Notes: "Ask the user to exempt the app from Doze (keep-alive).",
	},
	{
		Key: "overlay", Manifest: []string{"SYSTEM_ALERT_WINDOW"},
		Entries:    []PermissionEntry{{Name: permPkg + "SYSTEM_ALERT_WINDOW", Protected: true}},
		Protection: PermissionSpecial, Runtime: false, Notes: "Draw over other apps; granted via system Settings.",
	},
	{
		Key:        "phone_state",
		Manifest:   []string{"READ_PHONE_STATE", "CALL_PHONE", "ANSWER_PHONE_CALLS", "READ_PHONE_NUMBERS"},
		Entries:    []PermissionEntry{permEntry("READ_PHONE_STATE"), permEntry("CALL_PHONE"), permEntry("ANSWER_PHONE_CALLS"), permEntry("READ_PHONE_NUMBERS")},
		Protection: PermissionDangerous, Runtime: true, Feature: "android.hardware.telephony",
		Notes: "Phone state and call control (remote control).",
	},
	{
		Key: "wifi_control", Manifest: []string{"CHANGE_WIFI_STATE", "NEARBY_WIFI_DEVICES"},
		Entries:    []PermissionEntry{permEntry("CHANGE_WIFI_STATE"), permEntry("NEARBY_WIFI_DEVICES")},
		Protection: PermissionDangerous, Runtime: true, Feature: "android.hardware.wifi",
		Notes: "Toggle Wi-Fi and list nearby devices (API 33+).",
	},
	{
		Key: "bluetooth", Manifest: []string{"BLUETOOTH_CONNECT", "BLUETOOTH_SCAN"},
		Entries:    []PermissionEntry{permEntry("BLUETOOTH_CONNECT"), permEntry("BLUETOOTH_SCAN")},
		Protection: PermissionDangerous, Runtime: true, Feature: "android.hardware.bluetooth",
		Notes: "API 31+ Bluetooth control.",
	},
	{
		Key: "device_admin", Manifest: []string{"BIND_DEVICE_ADMIN"},
		Entries:    []PermissionEntry{{Name: permPkg + "BIND_DEVICE_ADMIN", Protected: true}},
		Protection: PermissionSignature, Runtime: false, Notes: "Device administration (lock/wipe); enabled in Settings.",
	},
	{
		Key: "usage_stats", Manifest: []string{"PACKAGE_USAGE_STATS"},
		Entries:    []PermissionEntry{{Name: permPkg + "PACKAGE_USAGE_STATS", Protected: true}},
		Protection: PermissionSpecial, Runtime: false, Notes: "App usage stats; granted in Settings > Usage access.",
	},
	{
		Key: "packages", Manifest: []string{"QUERY_ALL_PACKAGES"},
		Entries:    []PermissionEntry{{Name: permPkg + "QUERY_ALL_PACKAGES", Protected: true}},
		Protection: PermissionSpecial, Runtime: false, Notes: "List installed packages (Play-restricted).",
	},
	{
		Key: "screen_control", Manifest: []string{"DISABLE_KEYGUARD", "EXPAND_STATUS_BAR"},
		Entries:    []PermissionEntry{permEntry("DISABLE_KEYGUARD"), permEntry("EXPAND_STATUS_BAR")},
		Protection: PermissionNormal, Notes: "Keyguard and status-bar control for remote control.",
	},
	{
		Key: "exact_alarm", Manifest: []string{"SCHEDULE_EXACT_ALARM"},
		Entries:    []PermissionEntry{permEntry("SCHEDULE_EXACT_ALARM")},
		Protection: PermissionSpecial, Runtime: false, Notes: "Exact scheduling (API 31+); granted in Settings.",
	},
	{
		Key: "notification_policy", Manifest: []string{"ACCESS_NOTIFICATION_POLICY"},
		Entries:    []PermissionEntry{permEntry("ACCESS_NOTIFICATION_POLICY")},
		Protection: PermissionNormal, Notes: "Read/modify Do Not Disturb state.",
	},
	{
		Key: "system_settings", Manifest: []string{"WRITE_SETTINGS"},
		Entries:    []PermissionEntry{{Name: permPkg + "WRITE_SETTINGS", Protected: true}},
		Protection: PermissionSpecial, Runtime: false, Notes: "Modify system settings; granted in Settings.",
	},
	{
		Key: "biometric", Manifest: []string{"USE_BIOMETRIC"},
		Entries:    []PermissionEntry{permEntry("USE_BIOMETRIC")},
		Protection: PermissionNormal, Notes: "Biometric prompt.",
	},
	{
		Key: "kill_background", Manifest: []string{"KILL_BACKGROUND_PROCESSES"},
		Entries:    []PermissionEntry{permEntry("KILL_BACKGROUND_PROCESSES")},
		Protection: PermissionNormal, Notes: "Stop background processes.",
	},

	// --- Special access & bound services ------------------------------------

	{
		Key: "vpn", Manifest: []string{"BIND_VPN_SERVICE"},
		Entries:    []PermissionEntry{{Name: permPkg + "BIND_VPN_SERVICE", Protected: true}},
		Protection: PermissionSignature, Runtime: false,
		Notes: "Device VPN tunnel via VpnService; enabled by user consent at Android.StartVPN.",
	},
	{
		Key: "notification_access", Manifest: []string{"BIND_NOTIFICATION_LISTENER_SERVICE"},
		Entries:    []PermissionEntry{{Name: permPkg + "BIND_NOTIFICATION_LISTENER_SERVICE", Protected: true}},
		Protection: PermissionSignature, Runtime: false,
		Notes: "Read/observe notifications; enabled in Settings > Notification access.",
	},
	{
		Key: "install_unknown_apps", Manifest: []string{"REQUEST_INSTALL_PACKAGES"},
		Entries:    []PermissionEntry{permEntry("REQUEST_INSTALL_PACKAGES")},
		Protection: PermissionNormal, Runtime: false,
		Notes: "Install APKs; granted via Settings > Install unknown apps (Special app access).",
	},
	{
		Key: "full_screen_intent", Manifest: []string{"USE_FULL_SCREEN_INTENT"},
		Entries:    []PermissionEntry{permEntry("USE_FULL_SCREEN_INTENT")},
		Protection: PermissionNormal, Runtime: false,
		Notes: "Launch a full-screen activity from a notification (Android 14+ restricted to calling/alarm apps).",
	},
	{
		Key: "call_screening", Manifest: []string{"BIND_SCREENING_SERVICE"},
		Entries:    []PermissionEntry{{Name: permPkg + "BIND_SCREENING_SERVICE", Protected: true}},
		Protection: PermissionSignature, Runtime: false,
		Notes: "CallScreeningService via the ROLE_CALL_SCREENING role (not the permission directly).",
	},
	{
		Key: "exact_alarm_install", Manifest: []string{"USE_EXACT_ALARM"},
		Entries:    []PermissionEntry{permEntry("USE_EXACT_ALARM")},
		Protection: PermissionNormal, Runtime: false,
		Notes: "Install-time exact-alarm grant (alarm-clock apps only; Play-restricted). Alternative to exact_alarm.",
	},
}

// permissionDefaultKeys are always emitted (the regular non-dangerous set).
var permissionDefaultKeys = Permissions{"internet", "network_state", "wifi_state", "vibrate", "wake_lock"}

var permissionsByKey = func() map[string]Permission {
	m := make(map[string]Permission, len(permissionCatalog))
	for _, p := range permissionCatalog {
		m[p.Key] = p
	}
	return m
}()

// Catalog returns every permission known to appkit, sorted by key.
func (Permissions) Catalog() []Permission {
	out := append([]Permission(nil), permissionCatalog...)
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Lookup returns the catalog entry for a canonical key.
func (Permissions) Lookup(key string) (Permission, bool) {
	p, ok := permissionsByKey[key]
	return p, ok
}

// Defaults returns the always-enabled regular permission keys.
func (Permissions) Defaults() Permissions {
	return append(Permissions(nil), permissionDefaultKeys...)
}

// Known reports whether key is a valid canonical permission key.
func (Permissions) Known(key string) bool {
	_, ok := permissionsByKey[key]
	return ok
}

// Normalize validates and de-duplicates p, preserving order and trimming
// surrounding whitespace. Unknown keys are an error so typos never silently
// drop a permission. The receiver is not modified; the result is a new slice.
func (p Permissions) Normalize() (Permissions, error) {
	seen := make(map[string]bool, len(p))
	out := make(Permissions, 0, len(p))
	for _, k := range p {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if !p.Known(k) {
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

// Expand resolves p (always including Defaults) into ordered, de-duplicated
// manifest entries.
func (p Permissions) Expand() ([]PermissionEntry, error) {
	norm, err := p.Normalize()
	if err != nil {
		return nil, err
	}
	// Defaults first, then user keys in order.
	ordered := append(p.Defaults(), norm...)
	seen := make(map[string]bool)
	var entries []PermissionEntry
	for _, k := range ordered {
		perm, ok := p.Lookup(k)
		if !ok {
			continue
		}
		for _, e := range perm.Entries {
			if seen[e.Name] {
				continue
			}
			seen[e.Name] = true
			entries = append(entries, e)
		}
	}
	return entries, nil
}

// UseXML renders the <uses-permission> block for p, including the default
// permissions. Unknown keys are an error.
func (p Permissions) UseXML() (string, error) {
	entries, err := p.Expand()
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

// UseFeaturesXML renders the <uses-feature android:required="false"> block for
// the optional hardware implied by p. It returns "" when no feature is implied.
func (p Permissions) UseFeaturesXML() (string, error) {
	norm, err := p.Normalize()
	if err != nil {
		return "", err
	}
	ordered := append(p.Defaults(), norm...)
	seen := make(map[string]bool)
	var feats []string
	for _, k := range ordered {
		perm, ok := p.Lookup(k)
		if !ok || perm.Feature == "" || seen[perm.Feature] {
			continue
		}
		seen[perm.Feature] = true
		feats = append(feats, perm.Feature)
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

// Has reports whether p contains key (exact match).
func (p Permissions) Has(key string) bool {
	for _, k := range p {
		if k == key {
			return true
		}
	}
	return false
}

// Add returns p with key appended if not already present. Unknown keys are
// rejected. The receiver is not modified.
func (p Permissions) Add(key string) (Permissions, error) {
	if !p.Known(key) {
		return nil, fmt.Errorf("unknown permission %q", key)
	}
	if p.Has(key) {
		return p, nil
	}
	return append(p, key), nil
}

// Remove returns p without key. The receiver is not modified.
func (p Permissions) Remove(key string) Permissions {
	out := make(Permissions, 0, len(p))
	for _, k := range p {
		if k != key {
			out = append(out, k)
		}
	}
	return out
}

// PermissionPreset is a named bundle of permission keys (used by
// `appkit perm add --preset <name>`).
type PermissionPreset struct {
	// Name is the preset identifier passed to `appkit perm add --preset`.
	Name string
	// Description explains what the preset enables.
	Description string
	// Keys are the permission keys in the preset.
	Keys Permissions
}

var presets = []PermissionPreset{
	{
		Name:        "keepalive",
		Description: "Keep the app alive in the background at all times (foreground service, boot, battery exemption, wake lock, notifications).",
		Keys: Permissions{
			"foreground_service", "boot", "battery_optimization", "wake_lock",
			"notifications", "screen_control",
		},
	},
	{
		Name:        "remote_control",
		Description: "Everything needed for full remote control of the phone over a reverse connection: accessibility UI automation, all sensors/inputs, messaging, calls, location, keep-alive.",
		Keys: Permissions{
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

// Presets returns all named permission presets.
func (Permissions) Presets() []PermissionPreset {
	return append([]PermissionPreset(nil), presets...)
}

func lookupPreset(name string) (PermissionPreset, bool) {
	for _, p := range presets {
		if p.Name == name {
			return p, true
		}
	}
	return PermissionPreset{}, false
}

// LookupPreset returns the preset with the given name.
func (Permissions) LookupPreset(name string) (PermissionPreset, bool) {
	return lookupPreset(name)
}

// ExpandPreset returns the permission keys of a named preset as a fresh list.
func (Permissions) ExpandPreset(name string) (Permissions, error) {
	p, ok := lookupPreset(name)
	if !ok {
		return nil, fmt.Errorf("unknown preset %q", name)
	}
	return append(Permissions(nil), p.Keys...), nil
}
