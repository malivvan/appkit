//go:build android

package appkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
)

// androidManager is the receiver for all Android-specific native capability
// methods. The package-level Android singleton is the entry point.
type androidManager struct{}

// Android exposes Android-specific native capabilities: share, haptics,
// biometrics, secure storage, sensors, camera, toast, permissions, and more.
var Android androidManager

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// --- Phase A: one-way actions -----------------------------------------------

// Share presents the Android share chooser (Intent.ACTION_SEND). The JSON
// payload may contain "text" and/or "url" keys.
func (androidManager) Share(jsonPayload string) { androidBridgeVoidString("share", jsonPayload) }

// OpenURL opens the given URL in the system browser (Intent.ACTION_VIEW).
func (androidManager) OpenURL(url string) { androidBridgeVoidString("openURL", url) }

// SetKeepAwake adds or clears FLAG_KEEP_SCREEN_ON on the activity window.
func (androidManager) SetKeepAwake(enabled bool) {
	androidBridgeVoidInt("setKeepAwake", boolToInt(enabled))
}

// SetTorch toggles the camera flash via CameraManager.setTorchMode.
func (androidManager) SetTorch(enabled bool) {
	androidBridgeVoidInt("setTorch", boolToInt(enabled))
}

// --- Phase B: state / query -------------------------------------------------

// SafeAreaJSON returns the system-bar insets ({top,bottom,left,right}) in px.
func (androidManager) SafeAreaJSON() string {
	s, _ := androidBridgeString("getSafeAreaJson")
	return s
}

// SetBrightness sets the window brightness, 0-100 (negative restores default).
func (androidManager) SetBrightness(pct int) { androidBridgeVoidInt("setBrightness", pct) }

// BrightnessJSON returns the current brightness as {"value":0.0-1.0}.
func (androidManager) BrightnessJSON() string {
	s, _ := androidBridgeString("getBrightnessJson")
	return s
}

// AppInfoJSON returns {name,version,build,bundleId} for the app.
func (androidManager) AppInfoJSON() string {
	s, _ := androidBridgeString("getAppInfoJson")
	return s
}

// SetOrientation locks orientation to "portrait", "landscape" or "auto".
func (androidManager) SetOrientation(mode string) {
	androidBridgeVoidString("setOrientation", mode)
}

// OrientationJSON returns the current orientation as {"orientation":"…"}.
func (androidManager) OrientationJSON() string {
	s, _ := androidBridgeString("getOrientationJson")
	return s
}

// SetStatusBar sets the status-bar appearance. JSON: {"style":"light|dark|
// default","hidden":bool,"color":"#RRGGBB"(optional)}.
func (androidManager) SetStatusBar(jsonPayload string) {
	androidBridgeVoidString("setStatusBar", jsonPayload)
}

// --- Phase C: async results / permissions -----------------------------------

// BiometricAuthenticate shows the BiometricPrompt. The outcome is delivered to
// the frontend as the "common:biometric" event {ok, error}.
func (androidManager) BiometricAuthenticate(reason string) {
	androidBridgeVoidString("authenticate", reason)
}

// Notify posts a local notification. JSON: {"title","body"}. Rich optional
// fields (channel/channelName/importance, group, ongoing, silent, color,
// actions, reply) are forwarded to the Android notification builder. Requests
// POST_NOTIFICATIONS on Android 13+. The posted id is reported in the
// "common:notification" event; action taps and inline replies arrive as
// "common:notificationAction" events.
func (androidManager) Notify(jsonPayload string) {
	androidBridgeVoidString("postNotification", jsonPayload)
}

// CancelNotification dismisses the notification with the given id.
func (androidManager) CancelNotification(id int) {
	androidBridgeVoidInt("cancelNotification", id)
}

// CancelAllNotifications dismisses every notification posted by the app.
func (androidManager) CancelAllNotifications() {
	androidBridgeVoid("cancelAllNotifications")
}

// PushToken returns the cached FCM registration token, or "" when the push
// module is disabled or no token has arrived yet. Requires the opt-in
// `push: { fcm: true }` section in appkit.yml.
func (androidManager) PushToken() string {
	s, _ := androidBridgeString("getPushToken")
	return s
}

// Schedule arms a one-shot background alarm that delivers payload as the
// "common:schedule" event. json: {"id":int,"triggerAtMs":epochMillis,"payload":"..."}.
// Exact alarms are used when permitted (Android 12+ SCHEDULE_EXACT_ALARM),
// otherwise inexact-and-idle.
func (androidManager) Schedule(jsonPayload string) {
	androidBridgeVoidString("schedule", jsonPayload)
}

// CancelSchedule disarms a previously scheduled alarm by id.
func (androidManager) CancelSchedule(id int) {
	androidBridgeVoidInt("cancelSchedule", id)
}

// SecureSet stores a key-value pair in encrypted storage.
func (androidManager) SecureSet(key, value string) error {
	if key == "" {
		return errors.New("secure storage: empty key")
	}
	payload, _ := json.Marshal(map[string]string{"key": key, "value": value})
	s, ok := androidBridgeStringString("secureSet", string(payload))
	if !ok {
		return errors.New("secure storage: bridge call failed")
	}
	return androidParseOkError(s)
}

// SecureGet reads a value from encrypted storage.
func (androidManager) SecureGet(key string) (string, bool, error) {
	if key == "" {
		return "", false, errors.New("secure storage: empty key")
	}
	s, ok := androidBridgeStringString("secureGet", key)
	if !ok {
		return "", false, errors.New("secure storage: bridge call failed")
	}
	var env struct {
		Ok    bool   `json:"ok"`
		Found bool   `json:"found"`
		Value string `json:"value"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(s), &env); err != nil {
		return "", false, fmt.Errorf("secure storage: %w", err)
	}
	if !env.Ok {
		return "", false, errors.New("secure storage: " + env.Error)
	}
	return env.Value, env.Found, nil
}

// SecureDelete removes a value from encrypted storage.
func (androidManager) SecureDelete(key string) error {
	if key == "" {
		return errors.New("secure storage: empty key")
	}
	s, ok := androidBridgeStringString("secureDelete", key)
	if !ok {
		return errors.New("secure storage: bridge call failed")
	}
	return androidParseOkError(s)
}

// --- Phase D: sensors & hardware --------------------------------------------

// Haptic plays a haptic pattern. type: impact-light|impact-medium|impact-heavy|
// success|warning|error|selection.
func (androidManager) Haptic(hapticType string) {
	androidBridgeVoidString("haptic", hapticType)
}

// GetLocation requests a one-shot location fix. Emits "common:location"
// {lat,lng,accuracy} or {error}. Requests ACCESS_FINE_LOCATION on first use.
func (androidManager) GetLocation() { androidBridgeVoid("getLocation") }

// SetMotion starts/stops accelerometer updates, streamed as "common:motion".
func (androidManager) SetMotion(enabled bool) {
	androidBridgeVoidInt("setMotion", boolToInt(enabled))
}

// SetProximity enables/disables the proximity sensor, reported as
// "common:proximity".
func (androidManager) SetProximity(enabled bool) {
	androidBridgeVoidInt("setProximity", boolToInt(enabled))
}

// Speak speaks text via TextToSpeech.
func (androidManager) Speak(text string) { androidBridgeVoidString("speak", text) }

// StopSpeak stops any in-progress speech.
func (androidManager) StopSpeak() { androidBridgeVoid("stopSpeak") }

// StorageJSON returns {"free":bytes,"total":bytes}.
func (androidManager) StorageJSON() string {
	s, _ := androidBridgeString("getStorageJson")
	return s
}

// StoragePath returns the app's private internal files directory.
func (androidManager) StoragePath() string {
	s, _ := androidBridgeString("getStoragePath")
	return s
}

// PowerJSON returns {"level":0-1,"charging":bool,"lowPower":bool}.
func (androidManager) PowerJSON() string {
	s, _ := androidBridgeString("getPowerJson")
	return s
}

// NetworkJSON returns {"connected":bool,"type":"wifi|cellular|ethernet|none"}.
func (androidManager) NetworkJSON() string {
	s, _ := androidBridgeString("getNetworkJson")
	return s
}

// SetKeyboardWatch toggles "common:keyboard" {visible,height} reporting.
func (androidManager) SetKeyboardWatch(enabled bool) {
	androidBridgeVoidInt("setKeyboardWatch", boolToInt(enabled))
}

// SetScreenProtect toggles FLAG_SECURE (blocks screenshots/recording).
func (androidManager) SetScreenProtect(enabled bool) {
	androidBridgeVoidInt("setScreenProtect", boolToInt(enabled))
}

// --- Phase E: camera & background -------------------------------------------

// CapturePhoto captures a photo with the system camera. The result arrives as
// the "common:capture" event.
func (androidManager) CapturePhoto(jsonPayload string) {
	androidBridgeVoidString("capturePhoto", jsonPayload)
}

// CaptureVideo captures a video with the system camera.
func (androidManager) CaptureVideo(jsonPayload string) {
	androidBridgeVoidString("captureVideo", jsonPayload)
}

// StartForegroundService starts a keep-alive foreground service.
func (androidManager) StartForegroundService(jsonPayload string) {
	androidBridgeVoidString("startForegroundService", jsonPayload)
}

// StopForegroundService stops the foreground service.
func (androidManager) StopForegroundService() {
	androidBridgeVoid("stopForegroundService")
}

// --- Keep-alive / remote control -------------------------------------------

// AcquireWakeLock acquires a partial wake lock so the CPU keeps running while
// the screen is off (timeoutMs <= 0 holds until ReleaseWakeLock).
func (androidManager) AcquireWakeLock(timeoutMs int) {
	androidBridgeVoidInt("acquireWakeLock", timeoutMs)
}

// ReleaseWakeLock releases the keep-alive wake lock.
func (androidManager) ReleaseWakeLock() {
	androidBridgeVoid("releaseWakeLock")
}

// RequestIgnoreBatteryOptimization opens the system dialog to exempt the app
// from battery optimization.
func (androidManager) RequestIgnoreBatteryOptimization() {
	androidBridgeVoid("requestIgnoreBatteryOptimization")
}

// IsIgnoringBatteryOptimizations reports whether the app is exempt from battery
// optimization.
func (androidManager) IsIgnoringBatteryOptimizations() bool {
	s, _ := androidBridgeString("isIgnoringBatteryOptimizations")
	return s == "true"
}

// KeepAlive starts maximum keep-alive: foreground service + partial wake lock +
// battery-optimization request. Json: {"title","text","wakeLock":bool,"battery":bool}.
func (androidManager) KeepAlive(jsonPayload string) {
	androidBridgeVoidString("keepAlive", jsonPayload)
}

// PerformGlobalAction performs an accessibility global action (back/home/
// recents/notifications/quicksettings/power/lock/screenshot).
func (androidManager) PerformGlobalAction(action string) {
	androidBridgeVoidString("performGlobalAction", action)
}

// DispatchGesture dispatches a gesture through the accessibility service.
// Json: {"gestures":[{"type":"tap|swipe|longpress","x":..,"y":..,"x2":..,"y2":..,"duration":ms}]}.
func (androidManager) DispatchGesture(jsonPayload string) {
	androidBridgeVoidString("dispatchGesture", jsonPayload)
}

// --- Permissions ------------------------------------------------------------

// CheckPermission reports whether a runtime permission (by canonical key) has
// been granted.
func (androidManager) CheckPermission(key string) bool {
	perm, ok := permissionManifestName(key)
	if !ok {
		return false
	}
	s, _ := androidBridgeStringString("hasPermission", perm)
	return s == "true"
}

// RequestPermission requests a runtime permission (by canonical key). The
// result is delivered to the frontend as the "common:permission" event
// {name, granted}.
func (androidManager) RequestPermission(key string) {
	perm, ok := permissionManifestName(key)
	if !ok {
		return
	}
	androidBridgeVoidString("requestPermission", perm)
}

// RequestPermissions requests several runtime permissions (by canonical key).
func (androidManager) RequestPermissions(keys ...string) {
	for _, key := range keys {
		Android.RequestPermission(key)
	}
}

func permissionManifestName(key string) (string, bool) {
	p, ok := AndroidPermissionLookup(key)
	if !ok || len(p.Entries) == 0 {
		return "", false
	}
	return p.Entries[0].Name, true
}

func androidParseOkError(s string) error {
	var env struct {
		Ok    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(s), &env); err != nil {
		return fmt.Errorf("bridge response: %w", err)
	}
	if !env.Ok {
		return errors.New(env.Error)
	}
	return nil
}

// --- Special access & runtime capabilities ----------------------------------

// RequestAccessibility opens Settings > Accessibility so the user can enable
// the appkit accessibility service.
func (androidManager) RequestAccessibility() {
	androidBridgeVoid("openAccessibilitySettings")
}

// HasUsageAccess reports whether the app has Usage Access (PACKAGE_USAGE_STATS).
func (androidManager) HasUsageAccess() bool { return androidBridgeBool("hasUsageAccess") }

// RequestUsageAccess opens Settings > Usage access.
func (androidManager) RequestUsageAccess() { androidBridgeVoid("requestUsageAccess") }

// UsageStatsJSON queries usage stats for a range JSON:
// {"begin":ms,"end":ms,"interval":"daily|weekly|monthly|yearly|best"}.
func (androidManager) UsageStatsJSON(rangeJSON string) string {
	s, _ := androidBridgeStringString("usageStatsJson", rangeJSON)
	return s
}

// UsageEventsJSON queries usage events for a range JSON: {"begin":ms,"end":ms}.
func (androidManager) UsageEventsJSON(rangeJSON string) string {
	s, _ := androidBridgeStringString("usageEventsJson", rangeJSON)
	return s
}

// HasAllFilesAccess reports whether the app has All Files Access
// (MANAGE_EXTERNAL_STORAGE).
func (androidManager) HasAllFilesAccess() bool { return androidBridgeBool("hasAllFilesAccess") }

// RequestAllFilesAccess opens the system All files access settings screen.
func (androidManager) RequestAllFilesAccess() { androidBridgeVoid("requestAllFilesAccess") }

// CanInstallUnknownApps reports whether the app may install unknown apps.
func (androidManager) CanInstallUnknownApps() bool {
	return androidBridgeBool("canInstallUnknownApps")
}

// RequestInstallUnknownApps opens Settings > Install unknown apps.
func (androidManager) RequestInstallUnknownApps() { androidBridgeVoid("requestInstallUnknownApps") }

// InstallAPK presents the system installer for the APK at apkPath.
func (androidManager) InstallAPK(apkPath string) {
	androidBridgeVoidString("installApk", apkPath)
}

// CanWriteSettings reports whether the app has WRITE_SETTINGS access.
func (androidManager) CanWriteSettings() bool { return androidBridgeBool("canWriteSettings") }

// RequestWriteSettings opens Settings > Modify system settings.
func (androidManager) RequestWriteSettings() { androidBridgeVoid("requestWriteSettings") }

// SystemSettingGet reads a system setting. namespace is "system", "secure" or
// "global". Returns a JSON envelope {"ok":bool,"value":"..."}.
func (androidManager) SystemSettingGet(namespace, key string) string {
	payload, _ := json.Marshal(map[string]string{"namespace": namespace, "key": key})
	s, _ := androidBridgeStringString("systemSettingGet", string(payload))
	return s
}

// SystemSettingSet writes a system setting. namespace is "system", "secure" or
// "global". Returns a JSON envelope {"ok":bool}.
func (androidManager) SystemSettingSet(namespace, key, value string) string {
	payload, _ := json.Marshal(map[string]string{"namespace": namespace, "key": key, "value": value})
	s, _ := androidBridgeStringString("systemSettingSet", string(payload))
	return s
}

// HasNotificationPolicyAccess reports whether the app can read/modify Do Not
// Disturb.
func (androidManager) HasNotificationPolicyAccess() bool {
	return androidBridgeBool("hasNotificationPolicyAccess")
}

// RequestNotificationPolicyAccess opens Settings > Do Not Disturb access.
func (androidManager) RequestNotificationPolicyAccess() {
	androidBridgeVoid("requestNotificationPolicyAccess")
}

// NotificationPolicyJSON returns the current interruption filter and policy.
func (androidManager) NotificationPolicyJSON() string {
	s, _ := androidBridgeString("notificationPolicyJson")
	return s
}

// SetInterruptionFilter sets the Do Not Disturb interruption filter.
func (androidManager) SetInterruptionFilter(filter int) {
	androidBridgeVoidInt("setInterruptionFilter", filter)
}

// SetNotificationPolicy updates the Do Not Disturb policy from JSON.
func (androidManager) SetNotificationPolicy(jsonPayload string) {
	androidBridgeVoidString("setNotificationPolicy", jsonPayload)
}

// CanScheduleExactAlarms reports whether exact alarms are permitted (API 31+).
func (androidManager) CanScheduleExactAlarms() bool {
	return androidBridgeBool("canScheduleExactAlarms")
}

// RequestExactAlarmAccess opens Settings > Alarms & reminders.
func (androidManager) RequestExactAlarmAccess() {
	androidBridgeVoid("requestExactAlarmAccess")
}

// --- Notification access ----------------------------------------------------

// NotificationAccessEnabled reports whether the notification listener is
// enabled and connected.
func (androidManager) NotificationAccessEnabled() bool {
	return androidBridgeBool("notificationListenerConnected")
}

// RequestNotificationAccess opens Settings > Notification access.
func (androidManager) RequestNotificationAccess() {
	androidBridgeVoid("requestNotificationAccess")
}

// ActiveNotificationsJSON returns the currently-posted notifications as JSON.
func (androidManager) ActiveNotificationsJSON() string {
	s, _ := androidBridgeString("activeNotificationsJson")
	return s
}

// --- Device administration --------------------------------------------------

// DeviceAdminActive reports whether the appkit device admin is active.
func (androidManager) DeviceAdminActive() bool { return androidBridgeBool("deviceAdminActive") }

// RequestDeviceAdmin opens the system "Activate device admin" dialog.
func (androidManager) RequestDeviceAdmin() { androidBridgeVoid("requestDeviceAdmin") }

// RemoveDeviceAdmin deactivates the appkit device admin.
func (androidManager) RemoveDeviceAdmin() { androidBridgeVoid("removeDeviceAdmin") }

// LockNow locks the device immediately (requires an active device admin).
func (androidManager) LockNow() { androidBridgeVoid("lockNow") }

// WipeData performs a factory reset (requires an active device admin;
// irreversible).
func (androidManager) WipeData() { androidBridgeVoid("wipeData") }

// Reboot reboots the device (requires an active device admin).
func (androidManager) Reboot() { androidBridgeVoid("reboot") }

// ResetPassword resets the device password (requires an active device admin).
func (androidManager) ResetPassword(password string, flags int) bool {
	payload, _ := json.Marshal(map[string]any{"password": password, "flags": flags})
	s, _ := androidBridgeStringString("resetPassword", string(payload))
	return s == "true"
}

// SetPasswordMinimumLength sets the minimum password length policy.
func (androidManager) SetPasswordMinimumLength(n int) {
	androidBridgeVoidInt("setPasswordMinimumLength", n)
}

// SetPasswordQuality sets the password quality policy.
func (androidManager) SetPasswordQuality(quality int) {
	androidBridgeVoidInt("setPasswordQuality", quality)
}

// SetMaximumTimeToLock sets the maximum time to lock (ms) policy.
func (androidManager) SetMaximumTimeToLock(ms int) {
	androidBridgeVoidInt("setMaximumTimeToLock", ms)
}

// SetMaximumFailedPasswordsForWipe sets the failed-passwords-for-wipe policy.
func (androidManager) SetMaximumFailedPasswordsForWipe(n int) {
	androidBridgeVoidInt("setMaximumFailedPasswordsForWipe", n)
}

// --- Background location ----------------------------------------------------

// HasBackgroundLocation reports whether ACCESS_BACKGROUND_LOCATION is granted.
func (androidManager) HasBackgroundLocation() bool {
	return androidBridgeBool("hasBackgroundLocation")
}

// RequestBackgroundLocation requests ACCESS_BACKGROUND_LOCATION (after
// foreground location has been granted).
func (androidManager) RequestBackgroundLocation() {
	androidBridgeVoid("requestBackgroundLocation")
}

// StartLocationUpdates starts continuous background location updates.
// json: {"minTimeMs":5000,"minDistanceM":0}.
func (androidManager) StartLocationUpdates(jsonPayload string) {
	androidBridgeVoidString("startLocationUpdates", jsonPayload)
}

// StopLocationUpdates stops continuous background location updates.
func (androidManager) StopLocationUpdates() {
	androidBridgeVoid("stopLocationUpdates")
}

// --- VPN ---------------------------------------------------------------------

var (
	androidVPNMu sync.Mutex
	androidVPNFd = -1
)

func storeAndroidVPNFd(fd int) {
	androidVPNMu.Lock()
	androidVPNFd = fd
	androidVPNMu.Unlock()
}

// StartVPN prepares/launches the appkit VPN tunnel. configJSON:
// {"name":"...","addresses":["10.0.0.2/24"],"routes":["0.0.0.0/0"],
//
//	"dns":["1.1.1.1"],"mtu":1280,"blocking":true,
//	"allowedPackages":["com.example"],"disallowedPackages":[]}
func (androidManager) StartVPN(configJSON string) {
	androidBridgeVoidString("startVpn", configJSON)
}

// StopVPN tears down the VPN tunnel.
func (androidManager) StopVPN() { androidBridgeVoid("stopVpn") }

// VPNState returns the current tunnel state JSON ({"connected":bool,...}).
func (androidManager) VPNState() string {
	s, _ := androidBridgeString("getVpnState")
	return s
}

// VPNFile returns the established TUN file descriptor as an *os.File, valid
// while the VPN is connected. Callers read/write raw IP packets on it.
// Returns os.ErrInvalid when the tunnel is not connected.
func (androidManager) VPNFile() (*os.File, error) {
	androidVPNMu.Lock()
	fd := androidVPNFd
	androidVPNMu.Unlock()
	if fd < 0 {
		return nil, os.ErrInvalid
	}
	return os.NewFile(uintptr(fd), "appkit-vpn-tun"), nil
}

// --- Call screening ----------------------------------------------------------

var (
	androidScreenMu      sync.RWMutex
	androidScreenHandler func(detailsJSON string) string
)

// SetCallScreeningHandler registers the synchronous screening decision handler.
// It receives the incoming call details JSON and must return a decision JSON:
// {"action":"allow|reject|silence|block"}. It runs on a binder thread and must
// return quickly.
func (androidManager) SetCallScreeningHandler(h func(detailsJSON string) string) {
	androidScreenMu.Lock()
	androidScreenHandler = h
	androidScreenMu.Unlock()
}

// HasCallScreeningRole reports whether the app holds ROLE_CALL_SCREENING.
func (androidManager) HasCallScreeningRole() bool {
	return androidBridgeBool("hasCallScreeningRole")
}

// RequestCallScreeningRole opens the system role request for call screening.
func (androidManager) RequestCallScreeningRole() {
	androidBridgeVoid("requestCallScreeningRole")
}

func androidScreenCallJSON(detailsJSON string) string {
	androidScreenMu.RLock()
	h := androidScreenHandler
	androidScreenMu.RUnlock()
	if h == nil {
		return `{"action":"allow"}`
	}
	return h(detailsJSON)
}

// --- Firebase Cloud Messaging ------------------------------------------------

// FCMSubscribe subscribes to a Firebase Cloud Messaging topic (requires the
// push.fcm config section).
func (androidManager) FCMSubscribe(topic string) {
	androidBridgeVoidString("fcmSubscribe", topic)
}

// FCMUnsubscribe unsubscribes from a Firebase Cloud Messaging topic.
func (androidManager) FCMUnsubscribe(topic string) {
	androidBridgeVoidString("fcmUnsubscribe", topic)
}

// FCMDeleteToken deletes the current FCM registration token.
func (androidManager) FCMDeleteToken() {
	androidBridgeVoid("fcmDeleteToken")
}

// This file maps the Android OS lifecycle and system signals (battery, network,
// theme, screen lock, low memory) to typed appkit application events. The
// Android system-event receivers in MainActivity deliver them through the JNI
// export nativeEmitSystemEvent.

// AppEventType names an application event on Android.
type AppEventType string

const (
	EventActivityCreated      AppEventType = "android:ActivityCreated"
	EventActivityStarted      AppEventType = "android:ActivityStarted"
	EventActivityResumed      AppEventType = "android:ActivityResumed"
	EventActivityPaused       AppEventType = "android:ActivityPaused"
	EventActivityStopped      AppEventType = "android:ActivityStopped"
	EventApplicationLowMemory AppEventType = "android:ApplicationLowMemory"

	EventBatteryChanged AppEventType = "android:BatteryChanged"
	EventNetworkChanged AppEventType = "android:NetworkChanged"
	EventThemeChanged   AppEventType = "android:ThemeChanged"
	EventScreenLocked   AppEventType = "android:ScreenLocked"
	EventScreenUnlocked AppEventType = "android:ScreenUnlocked"

	EventAccessibilityEvent AppEventType = "android:accessibilityEvent"
	EventAccessibilityState AppEventType = "android:accessibilityState"

	EventVPNState            AppEventType = "android:vpnState"
	EventNotificationPosted  AppEventType = "android:notificationPosted"
	EventNotificationRemoved AppEventType = "android:notificationRemoved"
	EventListenerConnected   AppEventType = "android:notificationListenerConnected"
	EventDeviceAdminEnabled  AppEventType = "android:deviceAdminEnabled"
	EventDeviceAdminDisabled AppEventType = "android:deviceAdminDisabled"
	EventDeviceAdminPassword AppEventType = "android:deviceAdminPasswordChanged"
	EventCallScreening       AppEventType = "android:callScreening"
)

type appEventSub struct {
	id uint64
	cb func(data map[string]any)
}

var (
	appEventMu   sync.RWMutex
	appEventSubs = map[AppEventType][]appEventSub{}
	appEventSeq  atomic.Uint64
)

// OnAppEvent subscribes to a typed Android application event. The returned
// function unsubscribes.
func OnAppEvent(t AppEventType, cb func(data map[string]any)) func() {
	if cb == nil {
		return func() {}
	}
	id := appEventSeq.Add(1)
	appEventMu.Lock()
	appEventSubs[t] = append(appEventSubs[t], appEventSub{id: id, cb: cb})
	appEventMu.Unlock()
	return func() {
		appEventMu.Lock()
		defer appEventMu.Unlock()
		list := appEventSubs[t]
		kept := list[:0]
		for _, s := range list {
			if s.id != id {
				kept = append(kept, s)
			}
		}
		appEventSubs[t] = kept
	}
}

// emitAppEvent notifies Go subscribers and forwards the event to the page.
func emitAppEvent(t AppEventType, jsonStr string) {
	var data map[string]any
	if jsonStr != "" {
		_ = json.Unmarshal([]byte(jsonStr), &data)
	}
	appEventMu.RLock()
	subs := append([]appEventSub(nil), appEventSubs[t]...)
	appEventMu.RUnlock()
	for _, s := range subs {
		s.cb(data)
	}
	emitEventToJS(string(t), jsonStr)
}

// emitEventToJS dispatches a named event with an optional JSON payload to the
// page through appkit's events bridge (and to Go subscribers of the event).
func emitEventToJS(name, jsonStr string) {
	v := androidFirstView()
	if v == nil {
		return
	}
	var data any
	if jsonStr != "" {
		_ = json.Unmarshal([]byte(jsonStr), &data)
	}
	_ = v.Emit(name, data)
}

// androidFirstView returns the single view shown on Android, or nil.
func androidFirstView() *View {
	rt := activeRuntime.Load()
	if rt == nil {
		return nil
	}
	rt.viewsMu.Lock()
	defer rt.viewsMu.Unlock()
	for v := range rt.views {
		return v
	}
	return nil
}

// --- Android app services (appkit platform hooks) --------------------------

// setAppIcon is a no-op on Android: the launcher icon is baked into the APK at
// build time.
func setAppIcon(_ []byte, _ string) error { return nil }

// revealFile is not supported on Android.
func revealFile(_ string) error { return ErrUnsupported }

// newAutostartDriver is unsupported on Android (no login-autostart concept).
func newAutostartDriver(_ appSetup) autostartDriver { return nil }

// Android guarantees one process per application, so single-instance locking is
// a no-op: the OS already owns uniqueness.
func acquireInstanceLock(_ string, _ func([]string)) (*instanceGuard, error) {
	return &instanceGuard{release: func() error { return nil }}, nil
}

func sendInstanceMessage(_ string, _ []string) error { return nil }

// platformWebViewVersion asks the Java host for the installed Android System
// WebView package version.
func platformWebViewVersion() string {
	v, _ := androidBridgeString("getWebViewVersion")
	return v
}

// --- Accessibility / native tool catalog ------------------------------------

// AccessibilityConnected reports whether the accessibility service is enabled
// and connected. Requires the accessibility permission key.
func (androidManager) AccessibilityConnected() bool {
	return androidBridgeBool("accessibilityConnected")
}

// AccessibilitySnapshot returns the active window's accessibility tree as JSON
// ({"ok":true,"window":{...}}). Each node carries a "key" path usable with
// AccessibilityNodeAction.
func (androidManager) AccessibilitySnapshot() string {
	s, _ := androidBridgeString("accessibilitySnapshot")
	return s
}

// AccessibilityFind returns nodes whose text/content-description/view-id
// contains query, as JSON ({"ok":true,"matches":[...]}).
func (androidManager) AccessibilityFind(query string) string {
	s, _ := androidBridgeStringString("accessibilityFind", query)
	return s
}

// AccessibilityNodeAction performs an action on a node addressed by its
// snapshot key. json: {"key":"0/1/2","action":"click|longClick|scrollForward|scrollBackward|focus|setText","text":"..."}.
func (androidManager) AccessibilityNodeAction(jsonPayload string) {
	androidBridgeVoidString("accessibilityNodeAction", jsonPayload)
}

// AccessibilityScreenshot captures the screen (Android 11+); the result
// arrives as the "common:screenshot" event ({"ok":true,"mime":"image/png","data":"<base64>"}).
func (androidManager) AccessibilityScreenshot() {
	androidBridgeVoid("accessibilityScreenshot")
}

// NativeTool describes one Android.* capability in a form an MCP gateway can
// expose directly (name, description, JSON Schema for the input object). The
// gateway itself lives outside appkit; Android.Tools exposes this catalog.
type NativeTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func androidObjectSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func androidStringSchema(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func androidObjectPropSchema(desc string) map[string]any {
	return map[string]any{"type": "object", "description": desc}
}

var nativeToolCatalog = []NativeTool{
	{
		Name:        "android.performGlobalAction",
		Description: "Perform an accessibility global action.",
		InputSchema: androidObjectSchema(map[string]any{
			"action": androidStringSchema("back|home|recents|notifications|quicksettings|power|lock|screenshot"),
		}, "action"),
	},
	{
		Name:        "android.dispatchGesture",
		Description: "Dispatch a gesture (tap/swipe/longpress) via the accessibility service.",
		InputSchema: androidObjectSchema(map[string]any{
			"gestures": map[string]any{
				"type":        "array",
				"description": "Gesture list: {type,x,y,x2?,y2?,duration?}",
				"items":       map[string]any{"type": "object"},
			},
		}, "gestures"),
	},
	{
		Name:        "android.accessibilitySnapshot",
		Description: "Return the active window's accessibility tree as JSON.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.accessibilityFind",
		Description: "Find accessibility nodes matching a text/content-description/view-id query.",
		InputSchema: androidObjectSchema(map[string]any{
			"query": androidStringSchema("Substring to match"),
		}, "query"),
	},
	{
		Name:        "android.accessibilityNodeAction",
		Description: "Perform an action (click/longClick/scroll/focus/setText) on a node identified by its snapshot key.",
		InputSchema: androidObjectSchema(map[string]any{
			"key":    androidStringSchema("Node key from a snapshot, e.g. 0/1/2"),
			"action": androidStringSchema("click|longClick|scrollForward|scrollBackward|focus|setText"),
			"text":   androidStringSchema("Text to set for setText"),
		}, "key", "action"),
	},
	{
		Name:        "android.accessibilityScreenshot",
		Description: "Capture a screenshot (Android 11+); result is delivered as the common:screenshot event.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.notify",
		Description: "Post a local notification (supports actions, inline reply, channels and groups).",
		InputSchema: androidObjectSchema(map[string]any{
			"title": androidStringSchema("Notification title"),
			"body":  androidStringSchema("Notification body"),
			"json":  androidStringSchema("Full options JSON (overrides title/body)"),
		}),
	},
	{
		Name:        "android.share",
		Description: "Present the system share chooser.",
		InputSchema: androidObjectSchema(map[string]any{
			"text": androidStringSchema("Text to share"),
			"url":  androidStringSchema("URL to share"),
		}),
	},
	{
		Name:        "android.openURL",
		Description: "Open a URL in the system browser.",
		InputSchema: androidObjectSchema(map[string]any{
			"url": androidStringSchema("URL to open"),
		}, "url"),
	},
	{
		Name:        "android.secureGet",
		Description: "Read a value from encrypted storage.",
		InputSchema: androidObjectSchema(map[string]any{
			"key": androidStringSchema("Storage key"),
		}, "key"),
	},
	{
		Name:        "android.secureSet",
		Description: "Store a value in encrypted storage.",
		InputSchema: androidObjectSchema(map[string]any{
			"key":   androidStringSchema("Storage key"),
			"value": androidStringSchema("Value to store"),
		}, "key", "value"),
	},
	{
		Name:        "android.getLocation",
		Description: "Request a one-shot location fix; result arrives as the common:location event.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.checkPermission",
		Description: "Report whether a runtime permission (by canonical key) is granted.",
		InputSchema: androidObjectSchema(map[string]any{
			"key": androidStringSchema("Permission key from the catalog"),
		}, "key"),
	},
	{
		Name:        "android.schedule",
		Description: "Arm a one-shot background alarm that delivers a payload as the common:schedule event.",
		InputSchema: androidObjectSchema(map[string]any{
			"id":          map[string]any{"type": "integer", "description": "Alarm id"},
			"triggerAtMs": map[string]any{"type": "integer", "description": "Epoch milliseconds"},
			"payload":     androidStringSchema("Payload delivered with the event"),
		}, "triggerAtMs"),
	},
	{
		Name:        "android.requestAccessibility",
		Description: "Open Settings > Accessibility so the user can enable the accessibility service.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.startVpn",
		Description: "Start the VPN tunnel. Config JSON: {name,addresses,routes,dns,mtu,blocking}.",
		InputSchema: androidObjectSchema(map[string]any{
			"config": androidStringSchema("VPN config JSON"),
		}, "config"),
	},
	{
		Name:        "android.stopVpn",
		Description: "Stop the VPN tunnel.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.requestNotificationAccess",
		Description: "Open Settings > Notification access.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.activeNotifications",
		Description: "Return the currently posted notifications as JSON.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.requestUsageAccess",
		Description: "Open Settings > Usage access.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.usageStats",
		Description: "Query app usage stats for a time range.",
		InputSchema: androidObjectSchema(map[string]any{
			"range": androidStringSchema("Range JSON: {begin,end,interval}"),
		}, "range"),
	},
	{
		Name:        "android.requestAllFilesAccess",
		Description: "Open the system All files access settings.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.installApk",
		Description: "Present the system installer for an APK path.",
		InputSchema: androidObjectSchema(map[string]any{
			"path": androidStringSchema("APK file path"),
		}, "path"),
	},
	{
		Name:        "android.requestWriteSettings",
		Description: "Open Settings > Modify system settings.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.systemSettingGet",
		Description: "Read a system setting (namespace system|secure|global).",
		InputSchema: androidObjectSchema(map[string]any{
			"namespace": androidStringSchema("system|secure|global"),
			"key":       androidStringSchema("Setting key"),
		}, "key"),
	},
	{
		Name:        "android.systemSettingSet",
		Description: "Write a system setting (namespace system|secure|global).",
		InputSchema: androidObjectSchema(map[string]any{
			"namespace": androidStringSchema("system|secure|global"),
			"key":       androidStringSchema("Setting key"),
			"value":     androidStringSchema("Setting value"),
		}, "key", "value"),
	},
	{
		Name:        "android.notificationPolicyJson",
		Description: "Return the current Do Not Disturb config and policy.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.requestExactAlarmAccess",
		Description: "Open Settings > Alarms & reminders.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.requestDeviceAdmin",
		Description: "Open the system Activate device admin dialog.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.lockNow",
		Description: "Lock the device (requires active device admin).",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.wipeData",
		Description: "Factory reset the device (requires active device admin; irreversible).",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.requestCallScreeningRole",
		Description: "Open the system role request for call screening.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.requestBackgroundLocation",
		Description: "Request background location permission (after foreground location).",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
	{
		Name:        "android.startLocationUpdates",
		Description: "Start continuous background location updates.",
		InputSchema: androidObjectSchema(map[string]any{
			"json": androidStringSchema("JSON: {minTimeMs,minDistanceM}"),
		}),
	},
	{
		Name:        "android.ignoreBatteryOptimization",
		Description: "Open the dialog asking to exempt the app from battery optimization.",
		InputSchema: androidObjectSchema(map[string]any{}),
	},
}

// Tools returns the Android native capability catalog as a JSON array, for an
// MCP server/gateway to generate its tool list.
func (androidManager) Tools() string {
	data, _ := json.Marshal(nativeToolCatalog)
	return string(data)
}
