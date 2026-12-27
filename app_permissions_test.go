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
