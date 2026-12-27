package appkit

import (
	"strings"
	"testing"
)

func TestPermissionCatalogHasAllRequiredKeys(t *testing.T) {
	want := []string{
		"location", "camera", "microphone", "contacts", "storage", "sms",
		"call_log", "calendar", "sensors", "accessibility",
		"internet", "network_state", "wifi_state", "vibrate", "wake_lock",
	}
	for _, k := range want {
		if _, ok := AndroidPermissionLookup(k); !ok {
			t.Errorf("missing required permission key %q", k)
		}
	}
}

func TestPermissionCatalogHasSpecialCapabilityKeys(t *testing.T) {
	want := []string{
		"vpn", "accessibility", "notification_access", "usage_stats",
		"storage_all_files", "install_unknown_apps", "system_settings",
		"notification_policy", "exact_alarm", "battery_optimization",
		"full_screen_intent", "device_admin", "call_screening",
		"background_location", "exact_alarm_install",
	}
	for _, k := range want {
		if _, ok := AndroidPermissionLookup(k); !ok {
			t.Errorf("missing capability permission key %q", k)
		}
	}
}

func TestPermissionUseXMLSpecialKeys(t *testing.T) {
	xml, err := AndroidPermissionUseXML([]string{"vpn", "install_unknown_apps", "full_screen_intent"})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`<uses-permission android:name="android.permission.BIND_VPN_SERVICE" tools:ignore="ProtectedPermissions" />`,
		`<uses-permission android:name="android.permission.REQUEST_INSTALL_PACKAGES" />`,
		`<uses-permission android:name="android.permission.USE_FULL_SCREEN_INTENT" />`,
	} {
		if !strings.Contains(xml, line) {
			t.Errorf("manifest missing line:\n%s\ngot:\n%s", line, xml)
		}
	}
}

func TestBackgroundLocationIncludesForegroundServicePermissions(t *testing.T) {
	xml, err := AndroidPermissionUseXML([]string{"background_location"})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`android:name="android.permission.ACCESS_BACKGROUND_LOCATION"`,
		`android:name="android.permission.FOREGROUND_SERVICE"`,
		`android:name="android.permission.FOREGROUND_SERVICE_LOCATION"`,
	} {
		if !strings.Contains(xml, line) {
			t.Errorf("background_location manifest missing %q:\n%s", line, xml)
		}
	}
}

func TestPermissionRegularSetIsDefault(t *testing.T) {
	got := AndroidPermissionDefaultKeys()
	want := map[string]bool{"internet": true, "network_state": true, "wifi_state": true, "vibrate": true, "wake_lock": true}
	if len(got) != len(want) {
		t.Fatalf("default keys = %v, want %d keys", got, len(want))
	}
	for _, k := range got {
		if !want[k] {
			t.Errorf("unexpected default key %q", k)
		}
	}
}

func TestPermissionUseXMLDefaultsAndAttributes(t *testing.T) {
	xml, err := AndroidPermissionUseXML([]string{"camera", "storage", "accessibility"})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`<uses-permission android:name="android.permission.INTERNET" />`,
		`<uses-permission android:name="android.permission.VIBRATE" />`,
		`<uses-permission android:name="android.permission.CAMERA" />`,
		`<uses-permission android:name="android.permission.READ_EXTERNAL_STORAGE" android:maxSdkVersion="32" />`,
		`<uses-permission android:name="android.permission.WRITE_EXTERNAL_STORAGE" android:maxSdkVersion="32" />`,
		`<uses-permission android:name="android.permission.BIND_ACCESSIBILITY_SERVICE" tools:ignore="ProtectedPermissions" />`,
	} {
		if !strings.Contains(xml, line) {
			t.Errorf("manifest missing line:\n%s\ngot:\n%s", line, xml)
		}
	}
}

func TestPermissionUseXMLRejectsUnknown(t *testing.T) {
	if _, err := AndroidPermissionUseXML([]string{"not_a_permission"}); err == nil {
		t.Fatal("expected error for unknown permission")
	}
}

func TestPermissionAddRemoveDeduplicates(t *testing.T) {
	keys := []string{}
	keys, err := AndroidPermissionAdd(keys, "camera")
	if err != nil {
		t.Fatal(err)
	}
	keys, err = AndroidPermissionAdd(keys, "camera")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 {
		t.Fatalf("expected dedupe, got %v", keys)
	}
	keys = AndroidPermissionRemove(keys, "camera")
	if len(keys) != 0 {
		t.Fatalf("expected empty after remove, got %v", keys)
	}
	if _, err := AndroidPermissionAdd(keys, "bogus"); err == nil {
		t.Fatal("expected error for unknown key")
	}
}

func TestPermissionUseFeaturesOptional(t *testing.T) {
	xml, err := AndroidPermissionUseFeaturesXML([]string{"camera"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(xml, `android:name="android.hardware.camera" android:required="false"`) {
		t.Errorf("expected optional camera feature, got:\n%s", xml)
	}
}

func TestPermissionRemoteControlAndKeepAlivePresets(t *testing.T) {
	for _, name := range []string{"keepalive", "remote_control"} {
		keys, err := AndroidPermissionExpandPreset(name)
		if err != nil {
			t.Fatalf("preset %s: %v", name, err)
		}
		if _, err := AndroidPermissionNormalize(keys); err != nil {
			t.Fatalf("preset %s has invalid keys: %v", name, err)
		}
	}
	rc, _ := AndroidPermissionExpandPreset("remote_control")
	for _, must := range []string{
		"accessibility", "sms", "call_log", "contacts", "calendar",
		"location", "background_location", "camera", "microphone", "storage",
		"sensors", "foreground_service", "boot", "battery_optimization",
		"wake_lock", "overlay", "device_admin", "notifications",
		"vpn", "notification_access", "install_unknown_apps",
		"full_screen_intent", "call_screening", "storage_all_files",
		"exact_alarm_install",
	} {
		if !AndroidPermissionHas(rc, must) {
			t.Errorf("remote_control preset missing %q", must)
		}
	}
	ka, _ := AndroidPermissionExpandPreset("keepalive")
	for _, must := range []string{"foreground_service", "boot", "battery_optimization", "wake_lock", "notifications"} {
		if !AndroidPermissionHas(ka, must) {
			t.Errorf("keepalive preset missing %q", must)
		}
	}
}

func TestPermissionCatalogSortedAndPresetsAccessor(t *testing.T) {
	cat := AndroidPermissionCatalog()
	if len(cat) == 0 {
		t.Fatal("AndroidPermissionCatalog returned no permissions")
	}
	for i := 1; i < len(cat); i++ {
		if cat[i-1].Key > cat[i].Key {
			t.Fatalf("catalog not sorted: %q before %q", cat[i-1].Key, cat[i].Key)
		}
	}
	for _, p := range cat {
		if p.Key == "" || len(p.Entries) == 0 {
			t.Errorf("catalog entry %+v missing key/entries", p)
		}
	}
	presets := AndroidPermissionPresets()
	if len(presets) == 0 {
		t.Fatal("AndroidPermissionPresets returned none")
	}
	seen := map[string]bool{}
	for _, p := range presets {
		if p.Name == "" || len(p.Keys) == 0 {
			t.Errorf("malformed preset %+v", p)
		}
		if seen[p.Name] {
			t.Errorf("duplicate preset %q", p.Name)
		}
		seen[p.Name] = true
		for _, k := range p.Keys {
			if !AndroidPermissionKnown(k) {
				t.Errorf("preset %q has unknown key %q", p.Name, k)
			}
		}
	}
	if !seen["keepalive"] || !seen["remote_control"] {
		t.Fatalf("expected keepalive and remote_control presets, got %v", seen)
	}

	// Removing a key that is not present leaves the list unchanged.
	keys := AndroidPermissionRemove([]string{"camera", "location"}, "sms")
	if len(keys) != 2 || keys[0] != "camera" || keys[1] != "location" {
		t.Fatalf("AndroidPermissionRemove with missing key = %v", keys)
	}
}
