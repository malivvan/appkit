# PLAN.md — Android special-permission & bound-service capability expansion

> **Audience.** This plan is written to be executed by an AI coding agent
> (deepseek-flash under Reasonix) with no prior context on this repository.
> Everything it needs — exact file paths, exact existing symbol names, the
> established patterns, and the concrete steps — is spelled out below. Read the
> whole document before writing code.
>
> **Goal.** Add complete support for 15 Android capabilities (14 listed in the
> request + Firebase Cloud Messaging), reviewing what already exists and closing
> every implementation gap. The end state: each capability is reachable end to
> end from Go (`Android.<Method>`), flows through the existing Java host, is
> declared in the generated `AndroidManifest.xml` **only when its permission key
> is enabled**, has a runtime check/request path, emits typed events back to Go
> and the page, is exposed in the MCP tool catalog, and is covered by tests.

---

## Progress

- [x] **Phase 0 — Groundwork**: permission keys, manifest placeholders/conditionals,
      strings, `AppkitServiceEvents` + JNI export, `AppEventType` constants,
      presets, tests.
- [x] **Phase 1 — Runtime-granted capabilities**: usage stats, all files, install
      unknown apps, system settings, DND, exact alarms, accessibility request,
      battery MCP (MCP catalog entries handled in the Cross-cutting phase).
- [x] **Phase 2 — Bound services**: notification listener, device admin,
      background location service.
- [x] **Phase 3 — Complex services**: VPN (fd handoff + consent), call screening
      (role + handler), full-screen intent.
      _Note: the VPN service posts a regular ongoing notification rather than
      calling `startForeground`, because a `VpnService` has no API-34 foreground
      service type; the system keeps the process alive while the tunnel is up._
- [x] **Phase 4 — FCM finishing**: topics + docs + optional `fcm/` server module.
- [x] **Cross-cutting**: MCP tool catalog, README docs, `cmd_perm` hints.
- [x] **Final review**: compare against plan, fix gaps, run full verification, final commit.

### Review notes (gaps found and fixed during final review)

- **`background_location` needed the foreground-service permissions.** The
  `background_location` key declares `AppkitLocationService` (a `location`-typed
  foreground service) but previously did not pull in `FOREGROUND_SERVICE` /
  `FOREGROUND_SERVICE_LOCATION`, so enabling it without `foreground_service`
  would crash `startForeground` on API 34+. The catalog entry now includes both
  (deduplicated with the `foreground_service` key) and a test locks it in.
- **`HasBackgroundLocation` on API < 29**: there is no separate background
  grant before Android 10, so the check now falls back to foreground location
  instead of misreporting `false`.
- **Location service robustness**: `startForeground` in `AppkitLocationService`
  is wrapped so a missing permission stops the service cleanly instead of
  crashing the process.
- **VPN notification (deviation from §4.1)**: `AppkitVpnService` posts a regular
  ongoing notification via `NotificationManager` rather than calling
  `startForeground`, because a `VpnService` has no API-34 foreground-service
  type; the system keeps the process alive while the tunnel is established.
- **Demo (§5.3) intentionally left unchanged**: the plan marks it optional and
  warns against enabling sensitive keys in the default demo (Play Protect).
- **Optional FCM server module** is added as its own module (`fcm/`, with
  `make fcm-build`/`make fcm-test`) so `make check-imports` stays green for the
  library and `./cmd` modules.

**Verification run:** `gofmt -l .`, `go vet ./...`, `go test -short ./...`,
`go test -run 'Script|Bridge' -count=1 .`, `go test ./android/`, `make bench`,
`make check-imports`, `make cross cross-bsd`, `make cross-android`,
`make cmd-build cmd-vet cmd-test`, `make fcm-build fcm-test` all pass. The only
test that fails in this environment is the pre-existing desktop GTK
`TestCreationTimeGeometry` (no display / `xvfb-run` unavailable), unrelated to
the Android changes.

---

## 1. How the Android subsystem works (read first)

The Android backend is **three layers**, all rendered/generated at build time:

1. **Go library** (`appkit`, root module) — the developer-facing API
   `Android.<Method>` plus a JNI bridge to Java. Lives in `app_android.go`
   (API surface) and `lib_android.go` / `lib_android_nocgo.go` (bridge + JNI
   exports). `//go:build android` (and `android && cgo` / `android && !cgo`).
2. **Java host template** (`android/template/app/src/main/java/com/malivvan/appkit/*.java`)
   — the Activity (`MainActivity`), the bridge (`AppkitBridge`), the JS bridge
   (`AppkitJSBridge`), and a set of optional `Service`/`BroadcastReceiver`
   classes. This is a *template*: rendered into `~/.appkit/projects/<proj>-<hash>/`
   at build time by `android/build.go`.
3. **Build tool** (`android/` package, used by `cmd/`) — parses `appkit.yml`,
   expands the `permissions:` list into `<uses-permission>`/`<uses-feature>`
   XML and into **gated** `<service>`/`<receiver>` manifest blocks, then renders
   the Gradle project and compiles the Go code to `libappkit.so` with the NDK.

### 1.1 The Go → Java call path (existing, reuse it)

`app_android.go` methods call one of these bridge helpers (defined in
`lib_android.go`, with no-cgo stubs in `lib_android_nocgo.go`):

| Go helper | JNI signature | Java method it looks up on `AppkitBridge` |
|---|---|---|
| `androidBridgeVoid(m)` | `()V` | `public void m()` |
| `androidBridgeVoidString(m, s)` | `(Ljava/lang/String;)V` | `public void m(String)` |
| `androidBridgeVoidInt(m, i)` | `(I)V` | `public void m(int)` |
| `androidBridgeVoidIntString(m, i, s)` | `(ILjava/lang/String;)V` | `public void m(int, String)` |
| `androidBridgeBool(m)` | `()Z` | `public boolean m()` |
| `androidBridgeString(m)` | `()Ljava/lang/String;` | `public String m()` |
| `androidBridgeStringString(m, s)` | `(Ljava/lang/String;)Ljava/lang/String;` | `public String m(String)` |

**Rule:** every new Go→Java method **must** be a `public` method on
`AppkitBridge` with one of the signatures above. Do **not** add new C glue in
`lib_android.go` unless a capability genuinely needs a type that is not already
covered (this plan needs **none**). If you must add one, mirror it in
`lib_android_nocgo.go` (the `!cgo` stubs) in the same commit.

### 1.2 The Java → Go event path (existing, reuse it)

- A Java class declares `private static native void nativeX(...);` and Go adds a
  matching `//export Java_com_malivvan_appkit_<Class>_nativeX` in `lib_android.go`
  (cgo file only — `//go:build android && cgo`). See the existing
  `Java_com_malivvan_appkit_AppkitAccessibilityService_nativeAccessibilityEvent`
  and `..._nativeAccessibilityState`.
- Events reach Go subscribers via `emitAppEvent(AppEventType, json)` (which also
  forwards to the page through `emitEventToJS`). `OnAppEvent(type, cb)` is the
  subscription API. Event type constants live in `app_android.go` as
  `AppEventType` (`EventActivityCreated`, `EventBatteryChanged`,
  `EventAccessibilityEvent`, …).
- Custom (non-`AppEventType`) page events are emitted via
  `AppkitBridge.emitEvent(name, json)` → `nativeEmitEvent` → `emitEventToJS`.
  See the `common:*` events in `AppkitBridge.java`.

### 1.3 The manifest gating path (existing, reuse it)

1. `app_permissions.go` — `permissionCatalog` is the **authoritative** list of
   permission keys. Each `AndroidPermission` has `Key`, `Manifest` (names
   without the `android.permission.` prefix), `Entries` (`AndroidPermissionEntry`
   with optional `MaxAPI` / `Protected`), `Protection`
   (`normal`/`dangerous`/`signature`/`special`), `Runtime`, `Feature`, `Notes`.
   `permissionDefaultKeys` is the always-on set.
2. `android/manifest.go` — `manifestConditionals(cfg)` returns a map of
   `{{PLACEHOLDER}} → XML` for the **sensitive, gated** components
   (accessibility service, foreground service, boot receiver, push service).
   Everything defaults to `""`.
3. `android/template/app/src/main/AndroidManifest.xml` — contains `{{PERMISSIONS}}`,
   `{{FEATURES}}`, `{{PERMISSION_REMOVALS}}`, and one `{{…}}` line per gated
   component.
4. `android/build.go` — `generate()` builds `repl` (plain substitutions) and
   merges `manifestConditionals(cfg)`; `substitute()` does the replacement.

**The Play-Protect contract (do not break it):** a minimal app
(`appkit init` + `appkit build`, empty `permissions:` list) must declare **no**
sensitive component (no accessibility service, no VPN service, no notification
listener, no device admin, no call screening, no foreground service, no boot
receiver). Each such component is declared **only** when its permission key is
enabled. This is enforced by
`android/build_test.go` → `TestManifestConditionalSensitiveComponents`.

### 1.4 Binding-permission subtlety (important)

Permissions like `BIND_VPN_SERVICE`, `BIND_ACCESSIBILITY_SERVICE`,
`BIND_NOTIFICATION_LISTENER_SERVICE`, `BIND_DEVICE_ADMIN`,
`BIND_SCREENING_SERVICE` are **signature|privileged** and are granted by the
system, not requested. Two declarations are involved, and this repo already does
both for accessibility:

- a `<uses-permission android:name="…" tools:ignore="ProtectedPermissions" />`
  entry (a no-op but harmless, keeps the catalog uniform and surfaces the key in
  the manifest diff), and
- `android:permission="…"` **on the `<service>`/`<receiver>` element**, which is
  the part that actually matters.

Follow the exact accessibility precedent for every new bound service/receiver.

---

## 2. Current-state review (what exists vs. what is missing)

Legend: ✅ complete · 🟡 partial (key exists but runtime/service gaps) · ❌ absent.

| # | Capability | Permission key | Status | Existing surface | Main gap |
|---|---|---|---|---|---|
| 1 | VPN (`VpnService`+`BIND_VPN_SERVICE`) | `vpn` | ❌ | — | key + `AppkitVpnService` + fd handoff + Go API |
| 2 | Accessibility service | `accessibility` | ✅ | `AppkitAccessibilityService.java`, manifest gated, `Android.Accessibility*`, events, MCP tools | none (review only) |
| 3 | Notification access (`NotificationListenerService`) | `notification_access` | ❌ | — | key + service + events + Go API |
| 4 | Usage access (`PACKAGE_USAGE_STATS`) | `usage_stats` | 🟡 | key only | runtime check/request/query + Go API |
| 5 | All files access (`MANAGE_EXTERNAL_STORAGE`) | `storage_all_files` | 🟡 | key only | runtime check/request + Go API |
| 6 | Install unknown apps (`REQUEST_INSTALL_PACKAGES`) | `install_unknown_apps` | ❌ | — | key + check/request + install APK |
| 7 | System settings (`WRITE_SETTINGS`) | `system_settings` | 🟡 | key only | check/request + read/write API |
| 8 | Do Not Disturb (`ACCESS_NOTIFICATION_POLICY`) | `notification_policy` | 🟡 | key only | check/request + get/set policy/filter |
| 9 | Exact alarms (`SCHEDULE_EXACT_ALARM`) | `exact_alarm` | 🟡 | key + `schedule()` already falls back | check/request API + `USE_EXACT_ALARM` option |
| 10 | Ignore battery optimizations | `battery_optimization` | ✅ | `Android.RequestIgnoreBatteryOptimization`/`IsIgnoringBatteryOptimizations` | none (review only) |
| 11 | Full-screen intent (`USE_FULL_SCREEN_INTENT`) | `full_screen_intent` | ❌ | — | key + notification builder support |
| 12 | Device admin (`BIND_DEVICE_ADMIN`) | `device_admin` | 🟡 | key only | `DeviceAdminReceiver` + policies + Go API |
| 13 | Call screening (`CallScreeningService`) | `call_screening` | ❌ | — | key + service + role + Go handler |
| 14 | Background location (`ACCESS_BACKGROUND_LOCATION`) | `background_location` | 🟡 | key + one-shot `GetLocation` | request + continuous updates + location FGS |
| 15 | Firebase Cloud Messaging | `push.fcm` | 🟡 | `AppkitPushService`, `Android.PushToken`, token/message events | topics + full docs (+ optional server module) |

**Summary:** 4 capabilities are absent (`vpn`, `notification_access`,
`install_unknown_apps`, `full_screen_intent`, `call_screening` — five actually,
but 13 also includes a new service), 7 are permission-key-only and need runtime
APIs, 2 are essentially complete, FCM needs finishing. Everything below is the
plan to close these gaps.

---

## 3. Shared groundwork (do this first, once)

These changes are common to almost every capability. Do them before the
per-capability work.

### 3.1 New permission keys in `app_permissions.go`

Append to `permissionCatalog` (keep alphabetical-ish grouping; the catalog is
sorted at access time so order in the literal does not matter, but keep the
comment sections tidy). New keys and their entries:

```go
// VPN (VpnService). BIND_VPN_SERVICE is signature|privileged: the binding
// permission goes on the service element; this entry keeps the key visible
// in the manifest diff and mirrors the accessibility precedent.
{ Key: "vpn", Manifest: []string{"BIND_VPN_SERVICE"},
  Entries: []AndroidPermissionEntry{{Name: permPkg + "BIND_VPN_SERVICE", Protected: true}},
  Protection: AndroidPermissionSignature, Runtime: false,
  Notes: "Device VPN tunnel via VpnService; service enabled by user consent at Android.StartVPN." },

{ Key: "notification_access", Manifest: []string{"BIND_NOTIFICATION_LISTENER_SERVICE"},
  Entries: []AndroidPermissionEntry{{Name: permPkg + "BIND_NOTIFICATION_LISTENER_SERVICE", Protected: true}},
  Protection: AndroidPermissionSignature, Runtime: false,
  Notes: "Read/observe notifications; enabled in Settings > Notification access." },

{ Key: "install_unknown_apps", Manifest: []string{"REQUEST_INSTALL_PACKAGES"},
  Entries: []AndroidPermissionEntry{permEntry("REQUEST_INSTALL_PACKAGES")},
  Protection: AndroidPermissionNormal, Runtime: false,
  Notes: "Install APKs; granted via Settings > Install unknown apps (Special app access)." },

{ Key: "full_screen_intent", Manifest: []string{"USE_FULL_SCREEN_INTENT"},
  Entries: []AndroidPermissionEntry{permEntry("USE_FULL_SCREEN_INTENT")},
  Protection: AndroidPermissionNormal, Runtime: false,
  Notes: "Launch a full-screen activity from a notification (Android 14+ restricted to calling/alarm apps)." },

{ Key: "call_screening", Manifest: []string{"BIND_SCREENING_SERVICE"},
  Entries: []AndroidPermissionEntry{{Name: permPkg + "BIND_SCREENING_SERVICE", Protected: true}},
  Protection: AndroidPermissionSignature, Runtime: false,
  Notes: "CallScreeningService via the ROLE_CALL_SCREENING role (not the permission directly)." },

{ Key: "exact_alarm_install", Manifest: []string{"USE_EXACT_ALARM"},
  Entries: []AndroidPermissionEntry{permEntry("USE_EXACT_ALARM")},
  Protection: AndroidPermissionNormal, Runtime: false,
  Notes: "Install-time exact-alarm grant (alarm-clock apps only; Play-restricted). Alternative to exact_alarm." },
```

**Also:** `storage_all_files`, `system_settings`, `usage_stats`,
`notification_policy`, `exact_alarm`, `device_admin`, `background_location`,
`battery_optimization`, `accessibility` already exist — leave their
`AndroidPermission` structs as-is (they are correct). Do not rename keys: keys
are the public config surface.

### 3.2 New manifest placeholders

In `android/template/app/src/main/AndroidManifest.xml`, add placeholder lines
inside `<application>` (next to the existing `{{FOREGROUND_SERVICE}}` block):

```xml
{{VPN_SERVICE}}
{{NOTIFICATION_LISTENER_SERVICE}}
{{DEVICE_ADMIN_RECEIVER}}
{{CALL_SCREENING_SERVICE}}
{{LOCATION_SERVICE}}
```

(No placeholder for full-screen intent — it is a plain permission, not a
component; no placeholder for usage/all-files/settings/DND/exact-alarm —
they are runtime-granted, not components.)

### 3.3 Gated declarations in `android/manifest.go`

Add constants for each component (exact XML below) and wire them into
`manifestConditionals`. Extend the returned map with the new keys defaulting to
`""`, and set the value when the corresponding permission key is enabled via
`permissionKeyEnabled(cfg, key)`.

```go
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
```

In `manifestConditionals`:

```go
out := map[string]string{
    "{{PERMISSION_REMOVALS}}":            "",
    "{{FOREGROUND_SERVICE}}":             "",
    "{{BOOT_RECEIVER}}":                  "",
    "{{ACCESSIBILITY_SERVICE}}":          "",
    "{{PUSH_SERVICE}}":                   "",
    "{{VPN_SERVICE}}":                    "",
    "{{NOTIFICATION_LISTENER_SERVICE}}":  "",
    "{{DEVICE_ADMIN_RECEIVER}}":          "",
    "{{CALL_SCREENING_SERVICE}}":         "",
    "{{LOCATION_SERVICE}}":               "",
}
// …existing…
if permissionKeyEnabled(cfg, "vpn")                { out["{{VPN_SERVICE}}"] = vpnServiceDecl }
if permissionKeyEnabled(cfg, "notification_access"){ out["{{NOTIFICATION_LISTENER_SERVICE}}"] = notificationListenerServiceDecl }
if permissionKeyEnabled(cfg, "device_admin")       { out["{{DEVICE_ADMIN_RECEIVER}}"] = deviceAdminReceiverDecl }
if permissionKeyEnabled(cfg, "call_screening")     { out["{{CALL_SCREENING_SERVICE}}"] = callScreeningServiceDecl }
if permissionKeyEnabled(cfg, "background_location"){ out["{{LOCATION_SERVICE}}"] = locationServiceDecl }
```

### 3.4 New string resources

In `android/template/app/src/main/res/values/strings.xml` add (all the new
user-facing labels referenced from the new services):

```xml
<string name="vpn_service_description">Appkit VPN tunnel</string>
<string name="notification_listener_service_description">Appkit notification access</string>
<string name="call_screening_service_description">Appkit call screening</string>
<string name="device_admin_description">Appkit device administration</string>
```

(`accessibility_service_description` already exists.)

### 3.5 Shared event bridge for bound services (one new JNI export)

Bound services/receivers run in the same process but may be instantiated
**before** `AppkitBridge` (and therefore before the Go library is loaded by
`MainActivity`). Introduce a tiny helper so every new service/receiver gets a
uniform, robust event path:

New file `android/template/app/src/main/java/com/malivvan/appkit/AppkitServiceEvents.java`:

```java
package com.malivvan.appkit;

public final class AppkitServiceEvents {
    static {
        try { System.loadLibrary("appkit"); } catch (Throwable ignored) { }
    }
    private AppkitServiceEvents() { }
    private static native void nativeServiceEvent(String name, String json);
    /** Forward a typed event to Go (and the page) from any bound service/receiver. */
    public static void emit(String name, String json) {
        try { nativeServiceEvent(name, json); } catch (Throwable ignored) { }
    }
}
```

New JNI export in `lib_android.go` (cgo only), placed next to the existing
accessibility exports:

```go
//export Java_com_malivvan_appkit_AppkitServiceEvents_nativeServiceEvent
func Java_com_malivvan_appkit_AppkitServiceEvents_nativeServiceEvent(env *C.JNIEnv, obj C.jobject, jname C.jstring, jjson C.jstring) {
    // Decode jname/jjson exactly like nativeEmitSystemEvent and call
    // emitAppEvent(AppEventType(name), jsonStr).
}
```

**Every new bound service/receiver** (VPN, notification listener, device admin,
call screening) emits through `AppkitServiceEvents.emit(...)` — do **not** add a
separate native method per class.

### 3.6 New `AppEventType` constants (`app_android.go`)

```go
EventVPNState            AppEventType = "android:vpnState"
EventNotificationPosted  AppEventType = "android:notificationPosted"
EventNotificationRemoved AppEventType = "android:notificationRemoved"
EventListenerConnected   AppEventType = "android:notificationListenerConnected"
EventDeviceAdminEnabled  AppEventType = "android:deviceAdminEnabled"
EventDeviceAdminDisabled AppEventType = "android:deviceAdminDisabled"
EventDeviceAdminPassword AppEventType = "android:deviceAdminPasswordChanged"
EventCallScreening       AppEventType = "android:callScreening"
```

(For FCM, the existing `common:push` event via `emitPushEvent` already covers
token/message; topic results reuse `common:push`.)

### 3.7 Update presets

In `app_permissions.go` `presets`:

- `remote_control`: add `"vpn"`, `"notification_access"`, `"install_unknown_apps"`,
  `"full_screen_intent"`, `"call_screening"`, `"storage_all_files"`,
  `"exact_alarm_install"`. (It already contains `usage_stats`, `device_admin`,
  `background_location`, `exact_alarm`, `notification_policy`,
  `system_settings`.)
- `keepalive`: leave unchanged (full-screen intent is not part of keep-alive).

### 3.8 Groundwork tests

- `app_permissions_test.go`:
  - extend `TestPermissionCatalogHasAllRequiredKeys` (or add
    `TestPermissionCatalogHasSpecialCapabilityKeys`) to assert all 15 capability
    keys resolve: `vpn`, `accessibility`, `notification_access`, `usage_stats`,
    `storage_all_files`, `install_unknown_apps`, `system_settings`,
    `notification_policy`, `exact_alarm`, `battery_optimization`,
    `full_screen_intent`, `device_admin`, `call_screening`,
    `background_location`, and (FCM) that `PushConfig`/preset wiring is intact.
  - add assertions to `TestPermissionUseXMLDefaultsAndAttributes` for one new
    protected key (e.g. `BIND_VPN_SERVICE tools:ignore="ProtectedPermissions"`)
    and one normal key (`REQUEST_INSTALL_PACKAGES`, `USE_FULL_SCREEN_INTENT`).
  - update `TestPermissionRemoteControlAndKeepAlivePresets` to expect the new
    `remote_control` keys.
- `android/build_test.go` → extend `TestManifestConditionalSensitiveComponents`:
  - add every new component class name (`AppkitVpnService`,
    `AppkitNotificationListenerService`, `AppkitDeviceAdminReceiver`,
    `AppkitCallScreeningService`, `AppkitLocationService`) and binding
    permissions (`BIND_VPN_SERVICE`, `BIND_NOTIFICATION_LISTENER_SERVICE`,
    `BIND_DEVICE_ADMIN`, `BIND_SCREENING_SERVICE`) to the **minimal manifest
    must-not-contain** list.
  - add per-key `manifestFor(t, []string{...})` positive assertions: `vpn` →
    `AppkitVpnService`; `notification_access` → `AppkitNotificationListenerService`;
    `device_admin` → `AppkitDeviceAdminReceiver`; `call_screening` →
    `AppkitCallScreeningService`; `background_location` → `AppkitLocationService`.
- `android/push_test.go`: keep as-is (FCM gating already tested).

---

## 4. Capability-by-capability implementation

For each capability: **Current state → Gaps → Steps → New Go API → Events →
Done criteria.** Follow the patterns from §1 exactly; only the deltas are
written out.

---

### 4.1 VPN (`VpnService` + `BIND_VPN_SERVICE`) — key `vpn`

**Current state.** Nothing. No key, no service, no API.

**Design.** appkit provides the *thin* `VpnService` (Android-side) and hands the
established TUN **file descriptor** to Go; the developer's Go code owns the
actual packet processing (mirrors the `wireguard-go`/`libtailscale` pattern —
"Go engine + thin `VpnService`"). **No new Go dependency** (netstack is the
developer's choice; appkit only exposes `*os.File`). No byte-copy bridge glue:
Go opens the fd with `os.NewFile`, so arbitrary Go tunnel code can use it.

**Steps.**

1. New Java file `android/template/app/src/main/java/com/malivvan/appkit/AppkitVpnService.java`:

   ```java
   public class AppkitVpnService extends android.net.VpnService {
       private static volatile AppkitVpnService instance;
       private static volatile String pendingConfig;
       private static volatile String stateJson = "{\"connected\":false}";
       static { try { System.loadLibrary("appkit"); } catch (Throwable ignored) { } }
       private static native void nativeVpnEstablished(int fd);

       public static boolean isRunning() { return instance != null; }
       public static String getState() { return stateJson; }

       /** Build the tunnel from config JSON and hand the fd to Go. */
       public static void start(String configJson) { /* store pendingConfig; startForegroundService(this) via context */ }
       public static void stop() { AppkitVpnService svc = instance; if (svc != null) svc.stopSelf(); }

       @Override public int onStartCommand(Intent intent, int flags, int startId) {
           // 1. require an ongoing low-importance notification (channel "appkit_vpn"),
           //    startForeground(NOTIF_ID, notification).
           // 2. parse pendingConfig JSON: {name, addresses:[], routes:[], dns:[], mtu, blocking, allowedPackages:[], disallowedPackages:[]}
           // 3. Builder b = new Builder();
           //    b.setSession(name); for addr in addresses: b.addAddress(addr, prefix);
           //    for r in routes: b.addRoute(r, prefix); for d in dns: b.addDnsServer(d);
           //    if mtu>0: b.setMtu(mtu); if Build>=29 && blocking: b.setBlocking(true);
           //    optional: b.addAllowedApplication(pkg) / b.addDisallowedApplication(pkg).
           // 4. ParcelFileDescriptor pfd = b.establish(); if (pfd == null) { emit state error; stopSelf(); return START_NOT_STICKY; }
           // 5. instance = this; stateJson = connected; int fd = pfd.detachFd();
           //    nativeVpnEstablished(fd); AppkitServiceEvents.emit("android:vpnState", stateJson);
           //    return START_STICKY;
       }
       @Override public void onDestroy() { instance = null; stateJson = disconnected; AppkitServiceEvents.emit("android:vpnState", stateJson); }
       @Override public void onRevoke() { /* API 30+: user revoked VPN; same teardown as onDestroy */ }
   }
   ```

   (Format `addresses`/`routes` as `"cidr"` strings e.g. `"10.0.0.2/24"`,
   `"0.0.0.0/0"`; split on `/` into `addAddress(addr, prefixLen)`.)

2. New JNI export in `lib_android.go`:

   ```go
   //export Java_com_malivvan_appkit_AppkitVpnService_nativeVpnEstablished
   func Java_com_malivvan_appkit_AppkitVpnService_nativeVpnEstablished(env *C.JNIEnv, obj C.jobject, jfd C.jint) {
       storeAndroidVPNFd(int(jfd))      // see below; also emits nothing here
   }
   ```

3. In `app_android.go` (or a small `android && cgo` + `android && !cgo` pair of
   files, e.g. reuse `lib_android.go`/`lib_android_nocgo.go` for the fd store) add
   a package-level fd holder:

   ```go
   var androidVPNMu sync.Mutex
   var androidVPNFd = -1
   func storeAndroidVPNFd(fd int) { androidVPNMu.Lock(); androidVPNFd = fd; androidVPNMu.Unlock() }
   ```

4. `AppkitBridge` (Java) methods called from Go:

   ```java
   public void startVpn(final String json)        // mainHandler.post: handle consent then AppkitVpnService.start
   public void stopVpn()                          // AppkitVpnService.stop()
   public String getVpnState()                    // AppkitVpnService.getState()
   ```

   **Consent flow** (required by the platform): before the first tunnel,
   `VpnService.prepare(context)` returns a non-null `Intent` until the user
   consents. Implement it inside `startVpn`:
   - if `AppkitVpnService.isRunning()` → no-op (emit state).
   - `Intent prepare = VpnService.prepare(activity);` if `!= null` →
     `activity.startActivityForResult(prepare, VPN_REQUEST)` after stashing the
     config in `AppkitVpnService.pendingConfig`; `MainActivity.onActivityResult`
     forwards `VPN_REQUEST == requestCode` and `RESULT_OK` back to
     `AppkitBridge.vpnPrepareResult()` which then actually starts the service.
   - else start the service directly (`ContextCompat.startForegroundService`).
   Add `public static final int VPN_REQUEST = 7005;` to `MainActivity` and the
   matching `onActivityResult` branch.

**New Go API (`app_android.go`, `go:build android`):**

```go
// StartVPN prepares/launches the appkit VPN tunnel. configJSON:
// {"name":"...","addresses":["10.0.0.2/24"],"routes":["0.0.0.0/0"],
//  "dns":["1.1.1.1"],"mtu":1280,"blocking":true,
//  "allowedPackages":["com.example"],"disallowedPackages":[]}
func (androidManager) StartVPN(configJSON string) { androidBridgeVoidString("startVpn", configJSON) }

// StopVPN tears down the tunnel.
func (androidManager) StopVPN() { androidBridgeVoid("stopVpn") }

// VPNState returns the current tunnel state JSON ({"connected":bool,...}).
func (androidManager) VPNState() string { s, _ := androidBridgeString("getVpnState"); return s }

// VPNFile returns the established TUN file descriptor as an *os.File, valid
// while the VPN is connected. Callers read/write raw IP packets on it.
// Returns os.ErrInvalid when the tunnel is not connected.
func (androidManager) VPNFile() (*os.File, error) {
    androidVPNMu.Lock(); fd := androidVPNFd; androidVPNMu.Unlock()
    if fd < 0 { return nil, os.ErrInvalid }
    return os.NewFile(uintptr(fd), "appkit-vpn-tun"), nil
}
```

(`app_android.go` gains the `os` import; `os.NewFile` is valid on `GOOS=android`.)

**Events.** `android:vpnState` `{"connected":bool,"error":"..."}` (emitted on
connect, disconnect, revoke, and errors).

**Done criteria.** `go test ./...`, `make cross-android` (no-cgo android build
still compiles), extended manifest gating tests pass. Document that the
developer's tunnel engine lives in Go and reads/writes `Android.VPNFile()`.

---

### 4.2 Accessibility service — key `accessibility` (review only)

**Current state.** Complete: `AppkitAccessibilityService.java` (global actions,
gestures, snapshot/find/node actions, screenshot, event stream),
manifest gated by `accessibility`, `Android.AccessibilityConnected/Snapshot/
Find/NodeAction/Screenshot`, events `android:accessibilityEvent` /
`android:accessibilityState`, MCP tools present.

**Gaps to close (small).**

1. `permissionKeyEnabled` already gates the manifest; confirm no unconditional
   declaration remains (it does not).
2. **Request-path API:** there is currently no `Android.RequestAccessibility()`
   that deep-links to `Settings.ACTION_ACCESSIBILITY_SETTINGS` (the user must
   navigate manually). Add it for completeness:
   - Java `public void openAccessibilitySettings()` →
     `activity.startActivity(new Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))`.
   - Go `func (androidManager) RequestAccessibility() { androidBridgeVoid("openAccessibilitySettings") }`.
3. Add `Android.AccessibilitySnapshot`/`Find`/`NodeAction` MCP entries only if
   missing (they exist).

**Done criteria.** No regressions; `RequestAccessibility` added; existing tests
stay green.

---

### 4.3 Notification access (`NotificationListenerService`) — key `notification_access`

**Current state.** Nothing (the app can *post* notifications via
`Android.Notify`, but cannot *read* them).

**Steps.**

1. New Java file `android/template/app/src/main/java/com/malivvan/appkit/AppkitNotificationListenerService.java`:

   ```java
   public class AppkitNotificationListenerService extends NotificationListenerService {
       private static volatile AppkitNotificationListenerService instance;
       static { try { System.loadLibrary("appkit"); } catch (Throwable ignored) { } }
       public static boolean isConnected() { return instance != null; }
       public static String activeNotifications() { /* JSON list of getActiveNotifications(): package,key,title,text,postTime,channelId */ }

       @Override public void onListenerConnected() { instance = this; AppkitServiceEvents.emit("android:notificationListenerConnected", "{\"connected\":true}"); }
       @Override public void onListenerDisconnected() { instance = null; AppkitServiceEvents.emit("android:notificationListenerConnected", "{\"connected\":false}"); }
       @Override public void onNotificationPosted(StatusBarNotification sbn) { AppkitServiceEvents.emit("android:notificationPosted", jsonFor(sbn, false)); }
       @Override public void onNotificationRemoved(StatusBarNotification sbn) { AppkitServiceEvents.emit("android:notificationRemoved", jsonFor(sbn, true)); }
   }
   ```

   `jsonFor` serializes: `package`, `key`, `id`, `tag`, `postTime`, `title`,
   `text` (from `Notification.extras` `EXTRA_TITLE`/`EXTRA_TEXT`), `channelId`
   (API 26+), `ongoing`, `group`, `category`. Use try/catch around everything;
   never throw.

2. `AppkitBridge` methods:

   ```java
   public boolean notificationListenerConnected()   // AppkitNotificationListenerService.isConnected()
   public void requestNotificationAccess()          // ACTION_NOTIFICATION_LISTENER_SETTINGS
   public String activeNotificationsJson()          // AppkitNotificationListenerService.activeNotifications()
   ```

3. Go API (`app_android.go`):

   ```go
   // NotificationAccessEnabled reports whether the notification listener is
   // enabled and connected.
   func (androidManager) NotificationAccessEnabled() bool { return androidBridgeBool("notificationListenerConnected") }
   // RequestNotificationAccess opens Settings > Notification access.
   func (androidManager) RequestNotificationAccess() { androidBridgeVoid("requestNotificationAccess") }
   // ActiveNotificationsJSON returns the currently-posted notifications as JSON.
   func (androidManager) ActiveNotificationsJSON() string { s, _ := androidBridgeString("activeNotificationsJson"); return s }
   ```

**Events.** `android:notificationPosted` / `android:notificationRemoved`
(object payloads), `android:notificationListenerConnected` (`{"connected":bool}`).
Subscribable via `OnAppEvent`.

**Done criteria.** Gated manifest; runtime check/request; event stream; tests.

---

### 4.4 Usage access (`PACKAGE_USAGE_STATS`) — key `usage_stats` (exists)

**Current state.** Key only.

**Steps.**

1. `AppkitBridge` methods (all under try/catch, run queries off the main thread
   where they touch `UsageStatsManager`):

   ```java
   public boolean hasUsageAccess() {
       AppOpsManager m = (AppOpsManager) activity.getSystemService(Context.APP_OPS_SERVICE);
       int mode = m.checkOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS, android.os.Process.myUid(), activity.getPackageName());
       return mode == AppOpsManager.MODE_ALLOWED;
   }
   public void requestUsageAccess()            // ACTION_USAGE_ACCESS_SETTINGS
   public String usageStatsJson(String range)  // range JSON: {"begin":ms,"end":ms,"interval":"daily|weekly|monthly|yearly|best"}
       // UsageStatsManager.queryUsageStats(interval, begin, end) → JSON array
       // {packageName, firstTimeStamp,lastTimeStamp,totalTimeInForeground,lastTimeUsed}
   public String usageEventsJson(String range) // queryEvents(begin,end) → JSON array of events
   ```

2. Go API:

   ```go
   func (androidManager) HasUsageAccess() bool                 { return androidBridgeBool("hasUsageAccess") }
   func (androidManager) RequestUsageAccess()                  { androidBridgeVoid("requestUsageAccess") }
   func (androidManager) UsageStatsJSON(rangeJSON string) string { s, _ := androidBridgeStringString("usageStatsJson", rangeJSON); return s }
   func (androidManager) UsageEventsJSON(rangeJSON string) string { s, _ := androidBridgeStringString("usageEventsJson", rangeJSON); return s }
   ```

3. Add MCP tool entries `android.usageStats` / `android.usageEvents`.

**Done criteria.** Check/request/query all reachable from Go.

---

### 4.5 All files access (`MANAGE_EXTERNAL_STORAGE`) — key `storage_all_files` (exists)

**Current state.** Key only.

**Steps.**

1. `AppkitBridge`:

   ```java
   public boolean hasAllFilesAccess()   // Environment.isExternalStorageManager()
   public void requestAllFilesAccess()  // API 30+: ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION, data Uri "package:<pkg>";
                                        // else ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION
   ```

2. Go API:

   ```go
   func (androidManager) HasAllFilesAccess() bool { return androidBridgeBool("hasAllFilesAccess") }
   func (androidManager) RequestAllFilesAccess()  { androidBridgeVoid("requestAllFilesAccess") }
   ```

**Done criteria.** Check/request reachable; document Play-restricted categories.

---

### 4.6 Install unknown apps (`REQUEST_INSTALL_PACKAGES`) — key `install_unknown_apps`

**Current state.** Nothing.

**Steps.**

1. Extend `android/template/app/src/main/res/xml/file_paths.xml` with a path for
   APKs (files-dir based so no storage permission is needed):

   ```xml
   <files-path name="apk" path="apk/" />
   ```

2. `AppkitBridge`:

   ```java
   public boolean canInstallUnknownApps()  // getPackageManager().canRequestPackageInstalls()
   public void requestInstallUnknownApps() // ACTION_MANAGE_UNKNOWN_APP_SOURCES, data "package:<pkg>"
   public void installApk(final String path)
       // mainHandler.post: copy to getFilesDir()/apk/install.apk if outside,
       // FileProvider.getUriForFile(pkg+".fileprovider", file),
       // Intent ACTION_VIEW, type "application/vnd.android.package-archive",
       // FLAG_GRANT_READ_URI_PERMISSION, startActivity. Emit "common:install"
       // {ok} or {error:"installer unavailable"}.
   ```

3. Go API:

   ```go
   func (androidManager) CanInstallUnknownApps() bool  { return androidBridgeBool("canInstallUnknownApps") }
   func (androidManager) RequestInstallUnknownApps()   { androidBridgeVoid("requestInstallUnknownApps") }
   // InstallAPK presents the system installer for the APK at the given path.
   func (androidManager) InstallAPK(apkPath string)    { androidBridgeVoidString("installApk", apkPath) }
   ```

**Done criteria.** Check/request/install reachable; the actual installation is
always the system installer (never appkit).

---

### 4.7 System settings (`WRITE_SETTINGS`) — key `system_settings` (exists)

**Current state.** Key only.

**Steps.**

1. `AppkitBridge`:

   ```java
   public boolean canWriteSettings()               // Settings.System.canWrite(activity)
   public void requestWriteSettings()              // ACTION_MANAGE_WRITE_SETTINGS, data "package:<pkg>"
   public String systemSettingGet(String reqJson)  // {"namespace":"system|secure|global","key":"..."} → {"ok":true,"value":"..."}
   public String systemSettingSet(String reqJson)  // same shape + "value" → putString/putInt/putFloat/putLong via Settings.{System,Secure,Global}
   ```

   Map namespace → `Settings.System` / `Settings.Secure` / `Settings.Global`.
   Document that `Settings.Global` writes are restricted (device owner only for
   many keys); wrap in try/catch and return `{"ok":false,"error":...}`.

2. Go API:

   ```go
   func (androidManager) CanWriteSettings() bool               { return androidBridgeBool("canWriteSettings") }
   func (androidManager) RequestWriteSettings()                { androidBridgeVoid("requestWriteSettings") }
   func (androidManager) SystemSettingGet(namespace, key string) string { s,_ := androidBridgeStringString("systemSettingGet", fmt.Sprintf(`{"namespace":%q,"key":%q}`, namespace, key)); return s }
   func (androidManager) SystemSettingSet(namespace, key, value string) string { s,_ := androidBridgeStringString("systemSettingSet", fmt.Sprintf(`{"namespace":%q,"key":%q,"value":%q}`, namespace, key, value)); return s }
   ```

   (Better: marshal the request with `encoding/json` instead of `fmt.Sprintf`
   — the existing `SecureSet` already shows the JSON-marshal idiom; follow it.)

**Done criteria.** Check/request/read/write reachable from Go with JSON envelopes.

---

### 4.8 Do Not Disturb (`ACCESS_NOTIFICATION_POLICY`) — key `notification_policy` (exists)

**Current state.** Key only.

**Steps.**

1. `AppkitBridge`:

   ```java
   public boolean hasNotificationPolicyAccess()   // NotificationManager.isNotificationPolicyAccessGranted()
   public void requestNotificationPolicyAccess()  // ACTION_NOTIFICATION_POLICY_ACCESS_SETTINGS
   public String notificationPolicyJson()         // {filter:int, policy:{...}} from getCurrentInterruptionFilter()+getNotificationPolicy()
   public void setInterruptionFilter(int filter)  // NotificationManager.setInterruptionFilter(filter)
   public void setNotificationPolicy(String json) // parse json → NotificationManager.Policy(prioCallers, prioCalls, prioMessages, prioChannels, prioMediaSystem, suppressedEffects, categories)
   ```

2. Go API:

   ```go
   func (androidManager) HasNotificationPolicyAccess() bool { return androidBridgeBool("hasNotificationPolicyAccess") }
   func (androidManager) RequestNotificationPolicyAccess()  { androidBridgeVoid("requestNotificationPolicyAccess") }
   func (androidManager) NotificationPolicyJSON() string    { s,_ := androidBridgeString("notificationPolicyJson"); return s }
   func (androidManager) SetInterruptionFilter(filter int)  { androidBridgeVoidInt("setInterruptionFilter", filter) }
   func (androidManager) SetNotificationPolicy(json string) { androidBridgeVoidString("setNotificationPolicy", json) }
   ```

**Done criteria.** Get/set filter & policy + check/request reachable from Go.

---

### 4.9 Exact alarms (`SCHEDULE_EXACT_ALARM` / `USE_EXACT_ALARM`) — key `exact_alarm` (+ new `exact_alarm_install`)

**Current state.** `exact_alarm` key exists; `AppkitBridge.schedule()` already
checks `AlarmManager.canScheduleExactAlarms()` and falls back to
inexact-and-idle. Missing the explicit user-facing surface.

**Steps.**

1. `AppkitBridge`:

   ```java
   public boolean canScheduleExactAlarms() // API 31+: am.canScheduleExactAlarms(); pre-31: true
   public void requestExactAlarmAccess()   // ACTION_REQUEST_SCHEDULE_EXACT_ALARM, data "package:<pkg>"
   ```

2. Go API:

   ```go
   func (androidManager) CanScheduleExactAlarms() bool { return androidBridgeBool("canScheduleExactAlarms") }
   func (androidManager) RequestExactAlarmAccess()     { androidBridgeVoid("requestExactAlarmAccess") }
   ```

3. Document the two models: `exact_alarm` (user toggle) vs `exact_alarm_install`
   (`USE_EXACT_ALARM`, install-time, alarm-clock apps only). Emit
   `common:exactAlarm` `{"canScheduleExactAlarms":bool}` after the request
   returns (from `onResume` in `AppkitBridge`).

**Done criteria.** Check/request reachable; `schedule()` behavior unchanged and
documented.

---

### 4.10 Ignore battery optimizations — key `battery_optimization` (review only)

**Current state.** Complete: `Android.RequestIgnoreBatteryOptimization()`,
`Android.IsIgnoringBatteryOptimizations()`, `AppkitBridge.requestIgnoreBatteryOptimization` /
`isIgnoringBatteryOptimizations`, `keepAlive()` bundles it.

**Gaps.** None functional. Optional: emit `common:keepalive`
`{"ignoringBatteryOptimizations":bool}` already happens. Leave as-is; add an MCP
tool entry `android.ignoreBatteryOptimization` if not present (it is not in
`nativeToolCatalog` yet — add it for parity).

---

### 4.11 Full-screen intent (`USE_FULL_SCREEN_INTENT`) — key `full_screen_intent`

**Current state.** Nothing.

**Steps.**

1. Extend `AppkitBridge.postNotification` to accept new JSON fields:

   ```json
   {
     "fullScreenIntent": true,
     "category": "call",            // maps to NotificationCompat.CATEGORY_CALL etc.
     "priority": "high"             // channel importance hint
   }
   ```

   Implementation inside `postNotification`:
   - when `fullScreenIntent` is true, build a launch `PendingIntent` (to
     `MainActivity`, or to `AppkitNotificationReceiver` for a full-screen
     activity) and call
     `b.setFullScreenIntent(pi, true)` (API < 34) / guarded by
     `NotificationManager.canUseFullScreenIntent()` (API 34+) — on 34+, fall back
     to `setContentIntent` + high-priority heads-up when FSI is not permitted.
   - `b.setCategory(cat)` and, if the channel is created on API 26+, set
     `NotificationChannel.IMPORTANCE_HIGH` when `"priority":"high"`.
   - On API 31+, use `PendingIntent.getActivity(..., pendingFlags(false))` with
     `setFullScreenIntent`.

2. Go API: no new method needed beyond `Notify` (the fields ride the existing
   JSON). Update the `Notify` doc comment to document `fullScreenIntent`,
   `category`, `priority`.

**Done criteria.** `Notify` can raise a full-screen notification when the key is
enabled; documented Android 14 restriction (FSI limited to calling/alarm apps).

---

### 4.12 Device admin (`BIND_DEVICE_ADMIN`) — key `device_admin` (exists)

**Current state.** Key only — **no** `DeviceAdminReceiver`, so the permission is
declared but unusable.

**Steps.**

1. New Java file `android/template/app/src/main/java/com/malivvan/appkit/AppkitDeviceAdminReceiver.java`:

   ```java
   public class AppkitDeviceAdminReceiver extends android.app.admin.DeviceAdminReceiver {
       static { try { System.loadLibrary("appkit"); } catch (Throwable ignored) { } }
       @Override public void onEnabled(Context c, Intent i) { AppkitServiceEvents.emit("android:deviceAdminEnabled", "{\"enabled\":true}"); }
       @Override public void onDisabled(Context c, Intent i) { AppkitServiceEvents.emit("android:deviceAdminDisabled", "{\"enabled\":false}"); }
       @Override public void onPasswordChanged(Context c, Intent i, android.os.UserHandle u) { AppkitServiceEvents.emit("android:deviceAdminPasswordChanged", "{}"); }
       @Override public void onPasswordFailed(Context c, Intent i, android.os.UserHandle u) { AppkitServiceEvents.emit("android:deviceAdminPasswordChanged", "{\"failed\":true}"); }
   }
   ```

2. New resource `android/template/app/src/main/res/xml/device_admin.xml`:

   ```xml
   <device-admin xmlns:android="http://schemas.android.com/apk/res/android">
       <uses-policies>
           <force-lock />
           <wipe-data />
           <reset-password />
           <limit-password />
       </uses-policies>
   </device-admin>
   ```

3. `AppkitBridge` (component `new ComponentName(activity, AppkitDeviceAdminReceiver.class)`,
   `DevicePolicyManager dpm = (DevicePolicyManager) getSystemService(DEVICE_POLICY_SERVICE)`):

   ```java
   public boolean deviceAdminActive()         // dpm.isAdminActive(component)
   public void requestDeviceAdmin()           // ACTION_ADD_DEVICE_ADMIN + EXTRA_DEVICE_ADMIN component + EXTRA_ADD_EXPLANATION
   public void removeDeviceAdmin()            // dpm.removeActiveAdmin(component)
   public void lockNow()                      // dpm.lockNow()
   public void wipeData()                     // dpm.wipeData(0)
   public void reboot()                       // dpm.reboot(component) (API 24+)
   public boolean resetPassword(String json)  // {password, flags} → dpm.resetPassword(password, flags)
   public void setPasswordMinimumLength(int n)   // dpm.setPasswordMinimumLength(component, n)
   public void setPasswordQuality(int q)         // dpm.setPasswordQuality(component, q)
   public void setMaximumTimeToLock(long ms)     // dpm.setMaximumTimeToLock(component, ms)
   public void setMaximumFailedPasswordsForWipe(int n) // dpm.setMaximumFailedPasswordsForWipe(component, n)
   ```

4. Go API:

   ```go
   func (androidManager) DeviceAdminActive() bool                       { return androidBridgeBool("deviceAdminActive") }
   func (androidManager) RequestDeviceAdmin()                           { androidBridgeVoid("requestDeviceAdmin") }
   func (androidManager) RemoveDeviceAdmin()                            { androidBridgeVoid("removeDeviceAdmin") }
   func (androidManager) LockNow()                                      { androidBridgeVoid("lockNow") }
   func (androidManager) WipeData()                                     { androidBridgeVoid("wipeData") }
   func (androidManager) Reboot()                                       { androidBridgeVoid("reboot") }
   func (androidManager) ResetPassword(password string, flags int) bool { return androidBridgeBool("resetPassword", ...) /* needs a string-arg variant → use androidBridgeStringString returning "true"/"false", or add a VoidIntString; prefer: Java returns String "true"/"false" */ }
   func (androidManager) SetPasswordMinimumLength(n int)                { androidBridgeVoidInt("setPasswordMinimumLength", n) }
   func (androidManager) SetPasswordQuality(q int)                      { androidBridgeVoidInt("setPasswordQuality", q) }
   func (androidManager) SetMaximumTimeToLock(ms int64)                 { /* pass ms as int via androidBridgeVoidInt; document int ms */ }
   func (androidManager) SetMaximumFailedPasswordsForWipe(n int)        { androidBridgeVoidInt("setMaximumFailedPasswordsForWipe", n) }
   ```

   **Note on `ResetPassword`:** `androidBridgeBool` only matches `()Z`. Either
   make `resetPassword` return `String` (`"true"`/`"false"`) and use
   `androidBridgeStringString` (arg = JSON `{"password":..,"flags":..}`), or add a
   new `(Ljava/lang/String;)Z` C helper. **Prefer** the `String`-returning JSON
   approach to avoid touching the C layer.

**Events.** `android:deviceAdminEnabled` / `android:deviceAdminDisabled` /
`android:deviceAdminPasswordChanged`.

**Done criteria.** Admin enable/disable flow, lock/wipe/reboot, password policy,
all reachable from Go; gated manifest; events wired.

---

### 4.13 Call screening (`CallScreeningService` + `BIND_SCREENING_SERVICE`) — key `call_screening`

**Current state.** Nothing.

**Design.** Third-party apps get call screening through the
`ROLE_CALL_SCREENING` role (the `BIND_SCREENING_SERVICE` permission is
`signature|privileged`; the role grants effective access). The Java
`CallScreeningService.onScreenCall(Call.Details)` calls a **synchronous** Go
handler that returns the decision as JSON.

**Steps.**

1. New Java file `android/template/app/src/main/java/com/malivvan/appkit/AppkitCallScreeningService.java`:

   ```java
   public class AppkitCallScreeningService extends android.telecom.CallScreeningService {
       static { try { System.loadLibrary("appkit"); } catch (Throwable ignored) { } }
       private static native String nativeScreenCall(String detailsJson);
       @Override public void onScreenCall(android.telecom.Call.Details details) {
           try {
               String json = detailsToJson(details);        // direction, handle/number, creationTime, verification status
               AppkitServiceEvents.emit("android:callScreening", json);
               String resp = nativeScreenCall(json);        // {"action":"allow|reject|silence|block"}
               String action = parseAction(resp);
               CallResponse.Builder b = new CallResponse.Builder();
               switch (action) {
                   case "reject": b.setRejectCall(true); break;
                   case "silence": b.setSilenceCall(true); break;
                   case "block": b.setDisallowCall(true); break;
                   case "allow": default: break;
               }
               respondToCall(details, b.build());
           } catch (Throwable t) {
               // never leave a call hanging: default to allow
               respondToCall(details, new CallResponse.Builder().build());
           }
       }
   }
   ```

2. `AppkitBridge`:

   ```java
   public boolean hasCallScreeningRole()  // RoleManager.isRoleHeld(ROLE_CALL_SCREENING) (API 29+)
   public void requestCallScreeningRole() // RoleManager.createRequestRoleIntent(ROLE_CALL_SCREENING)
   ```

3. Go side:
   - New JNI export:

     ```go
     //export Java_com_malivvan_appkit_AppkitCallScreeningService_nativeScreenCall
     func Java_com_malivvan_appkit_AppkitCallScreeningService_nativeScreenCall(env *C.JNIEnv, obj C.jobject, jjson C.jstring) C.jstring {
         // decode jjson → call the registered handler (below) → return the
         // decision JSON string via C.createJString.
     }
     ```

   - In `app_android.go` (or a small `android && cgo` / `android && !cgo` pair),
     a handler registry:

     ```go
     var androidCallScreeningHandler func(detailsJSON string) string
     // SetCallScreeningHandler registers the synchronous decision handler.
     // It receives the call details JSON and must return {"action":"allow|reject|silence|block"}.
     func (androidManager) SetCallScreeningHandler(h func(detailsJSON string) string) {
         androidCallScreeningMu.Lock(); androidCallScreeningHandler = h; androidCallScreeningMu.Unlock()
     }
     func (androidManager) HasCallScreeningRole() bool { return androidBridgeBool("hasCallScreeningRole") }
     func (androidManager) RequestCallScreeningRole()  { androidBridgeVoid("requestCallScreeningRole") }
     ```

     (The handler runs on the binder thread; it must return quickly — document
     that long work should pre-compute decisions.)

**Events.** `android:callScreening` (the incoming call details).

**Done criteria.** Role request/check, synchronous decision handler, events;
gated manifest.

---

### 4.14 Background location (`ACCESS_BACKGROUND_LOCATION`) — key `background_location` (exists)

**Current state.** Key exists; `Android.GetLocation` is one-shot/foreground only.

**Steps.**

1. New Java file `android/template/app/src/main/java/com/malivvan/appkit/AppkitLocationService.java`
   — a foreground service of type `location` that holds a
   `LocationManager.requestLocationUpdates` listener and emits
   `common:location` `{"lat","lng","accuracy","background":true,"time":ms}`:

   ```java
   public class AppkitLocationService extends android.app.Service {
       static { try { System.loadLibrary("appkit"); } catch (Throwable ignored) { } }
       public static final String ACTION_START = "com.malivvan.appkit.LOCATION_START";
       public static final String ACTION_STOP = "com.malivvan.appkit.LOCATION_STOP";
       // onStartCommand: startForeground(notif, FOREGROUND_SERVICE_TYPE_LOCATION),
       //   requestLocationUpdates(GPS+NETWORK, minTimeMs, minDistanceM, listener)
       //   → AppkitBridge.emitEvent("common:location", ...)
       // ACTION_STOP → stopSelf(); onDestroy removes listener.
   }
   ```

   Reuse the `pendingFlags`/notification-building idiom from
   `AppkitForegroundService`. Requires `FOREGROUND_SERVICE_LOCATION` (already in
   the `foreground_service` key) **and** `background_location` (the manifest
   declaration in §3.3 gates `AppkitLocationService` on `background_location`;
   additionally gate the `<uses-permission android:name="android.permission.FOREGROUND_SERVICE_LOCATION">`
   — already emitted by the `foreground_service` key).

2. `AppkitBridge`:

   ```java
   public boolean hasBackgroundLocation()    // checkSelfPermission(ACCESS_BACKGROUND_LOCATION) == GRANTED
   public void requestBackgroundLocation()   // if foreground granted: requestPermissions({ACCESS_BACKGROUND_LOCATION}, 1004);
                                             // if foreground not granted: request foreground first (reuse getLocation flow), then background
   public void startLocationUpdates(String json) // {minTimeMs, minDistanceM}; start AppkitLocationService (foreground); requires POST_NOTIFICATIONS on 33+
   public void stopLocationUpdates()             // stop AppkitLocationService
   ```

3. Go API:

   ```go
   func (androidManager) HasBackgroundLocation() bool  { return androidBridgeBool("hasBackgroundLocation") }
   func (androidManager) RequestBackgroundLocation()   { androidBridgeVoid("requestBackgroundLocation") }
   func (androidManager) StartLocationUpdates(json string) { androidBridgeVoidString("startLocationUpdates", json) }
   func (androidManager) StopLocationUpdates()         { androidBridgeVoid("stopLocationUpdates") }
   ```

**Done criteria.** Background permission request (ordered after foreground),
continuous background updates through a `location`-typed FGS, events streamed to
`common:location` with `"background":true`.

---

### 4.15 Firebase Cloud Messaging (FCM) — config `push: { fcm: true }`

**Current state (client).** `AppkitPushService extends FirebaseMessagingService`
(receives token + messages, posts a notification for notification-block
messages, forwards `common:push`); `Android.PushToken()`; token stored in
`SharedPreferences`; `build.gradle` adds firebase-messaging + google-services
plugin; `AppkitPushService.java` is copy-gated on `cfg.Push.FCM`; requires
`google-services.json`.

**Gaps to close.**

1. **Topic management** (client-side, no new dependency):
   - `AppkitBridge`:

     ```java
     public void fcmSubscribe(String topic)     // FirebaseMessaging.getInstance().subscribeToTopic(topic) + onSuccess/onFailure → emitPushEvent {"type":"topic","topic":..,"ok":..}
     public void fcmUnsubscribe(String topic)   // unsubscribeFromTopic(topic)
     public void fcmDeleteToken()               // FirebaseMessaging.getInstance().deleteToken()
     ```

   - Go API:

     ```go
     func (androidManager) FCMSubscribe(topic string)   { androidBridgeVoidString("fcmSubscribe", topic) }
     func (androidManager) FCMUnsubscribe(topic string) { androidBridgeVoidString("fcmUnsubscribe", topic) }
     func (androidManager) FCMDeleteToken()             { androidBridgeVoid("fcmDeleteToken") }
     ```

   - Add a `common:push` event type `"topic"` (buffered through
     `emitPushEvent` like messages).

2. **Docs & surface completeness.** Document the full contract: `google-services.json`
   placement, token lifecycle (`onNewToken`), data-only vs notification messages,
   tap routing (`app:newIntent`), and that **server-side sending** is not part of
   the client library.

3. **Optional standalone server module (Phase 4 — the one permitted dependency).**
   The request explicitly allows "an FCM package or similar". Because the FCM
   HTTP v1 API requires `net/http` (which `make check-imports` forbids in the
   `.` and `cmd` modules), ship it as its **own Go module** so the check stays
   green:

   ```
   fcm/
     go.mod      // module github.com/malivvan/appkit/fcm; requires google.golang.org/api/fcm/v1
     fcm.go      // Send(ctx, projectID, client, msg *messaging.Message) and thin helpers
     fcm_test.go // unit tests with httptest (server-side only; net/http is fine here)
   ```

   `fcm/` is **not imported** by the library; it is a developer convenience for
   their server. Do not add it to the root module's `go.mod`. Optionally add
   `fcm-build`/`fcm-test` Makefile targets (run `cd fcm && go build ./...` /
   `go test ./...`); leave `check-imports` (which loops over `.` and `cmd`) untouched.

**Done criteria.** Client: token + topics + data/notification messages + tap
routing all documented and reachable. Optional server module compiles and is
tested in isolation.

---

## 5. Cross-cutting follow-ups (apply once, at the end)

1. **MCP tool catalog** (`app_android.go` `nativeToolCatalog`): add entries for
   every new `Android.*` capability that makes sense as a tool, using
   `androidObjectSchema`/`androidStringSchema` (mirror the existing entries):
   `android.startVpn`, `android.stopVpn`, `android.requestNotificationAccess`,
   `android.activeNotifications`, `android.requestUsageAccess`,
   `android.usageStats`, `android.requestAllFilesAccess`,
   `android.installApk`, `android.requestWriteSettings`, `android.systemSettingGet`,
   `android.systemSettingSet`, `android.notificationPolicyJson`,
   `android.requestExactAlarmAccess`, `android.requestDeviceAdmin`,
   `android.lockNow`, `android.wipeData`, `android.requestCallScreeningRole`,
   `android.requestBackgroundLocation`, `android.startLocationUpdates`.
   Keep `Tools()` returning the full JSON array (it already marshals the catalog).

2. **Docs** (`README.md`): add an "Android special permissions & services" table
   mapping each capability → permission key → `Android.*` method(s) → event(s),
   plus the Settings path a user must visit to enable each special-access
   feature. Note Play-restricted features (`MANAGE_EXTERNAL_STORAGE`,
   `USE_EXACT_ALARM`, `REQUEST_IGNORE_BATTERY_OPTIMIZATIONS`,
   `USE_FULL_SCREEN_INTENT`, device admin, call screening role).

3. **Demo**: optionally extend `demo/` with a small Android-only section that
   exercises the safe, non-sensitive new APIs (notification access is
   sensitive; prefer documenting rather than enabling in the demo). Keep
   `demo/appkit.yml` `permissions: []` unless a specific, safe capability is
   demoed — do **not** enable sensitive keys in the default demo (Play Protect).

4. **`appkit perm`** (`cmd/cmd_perm.go`): after `perm add`, print a settings-path
   hint for the newly-added special keys, mirroring the existing
   `accessibility` warning (add cases for `vpn`, `notification_access`,
   `usage_stats`, `storage_all_files`, `install_unknown_apps`,
   `system_settings`, `notification_policy`, `exact_alarm`, `device_admin`,
   `call_screening`).

---

## 6. Ordering / phases

Work in dependency order; each phase leaves the tree green and buildable.

- **Phase 0 — Groundwork (§3):** keys, placeholders, `manifestConditionals`,
  strings, `AppkitServiceEvents` + one export, `AppEventType` constants, presets,
  and the shared tests. Verify `go test ./...`, `make cross-android`, and the
  extended manifest gating tests.
- **Phase 1 — Runtime-granted, no-new-service capabilities** (smallest, highest
  value): usage access (§4.4), all files (§4.5), install unknown apps (§4.6),
  system settings (§4.7), DND (§4.8), exact alarms (§4.9), accessibility request
  path (§4.2), battery optimization MCP parity (§4.10). These only add
  `AppkitBridge` methods + `Android.*` methods.
- **Phase 2 — New bound services:** notification listener (§4.3), device admin
  (§4.12), background location service (§4.14). Each adds a Java service/receiver
  + manifest gate + events.
- **Phase 3 — Complex services:** VPN (§4.1, fd handoff + consent flow), call
  screening (§4.13, role + synchronous handler), full-screen intent (§4.11,
  notification builder).
- **Phase 4 — FCM finishing + optional server module (§4.15).**

---

## 7. Definition of done (run all of these)

```bash
gofmt -l .                                   # nothing printed
go vet ./...
go test ./...                                # includes app_permissions_test.go
go test -race ./...                          # linux
go test -run 'Script|Bridge' -count=1 .      # JS bridge unchanged
make check-imports                            # no net/http or crypto/tls in . and cmd
make cross cross-bsd                          # desktop matrix still builds
make cross-android                            # CGO_ENABLED=0 GOOS=android builds (no-cgo stubs in sync)
make cmd-build cmd-vet cmd-test               # ./cmd module (perm CLI) intact
cd android && go test ./...                   # manifest gating + push tests green
# Optional Phase 4:
cd fcm && go build ./... && go test ./...
```

Additionally, a **manual smoke** (when an Android device/emulator + SDK are
available): `cd cmd && go run . --config demo/appkit.yml build` still produces a
minimal APK with no sensitive components; enabling a key (e.g.
`appkit perm add vpn`) renders the matching `<service>` and `<uses-permission>`
in `~/.appkit/projects/…/app/src/main/AndroidManifest.xml`.

---

## 8. Risks, caveats & invariants to respect

- **Play Protect sideload blocking.** Never declare a sensitive component
  unconditionally. Every new `<service>`/`<receiver>` and every `BIND_*`
  permission stays gated by its key (this is the whole point of §3.3).
- **No cgo except the JNI bridge** (AGENTS.md rule 1). All new Go→Java calls use
  the existing `androidBridge*` helpers; the only new `//export` functions are
  Java→Go callbacks in the existing `lib_android.go` cgo file, mirrored in
  `lib_android_nocgo.go` only if a new *Go→Java* helper is added (this plan adds
  none).
- **Kind-dispatch binding contract** (AGENTS.md rule 6): do not add reflection
  convenience; `Android.*` methods are plain Go methods, not bound via the JS
  kind-dispatch (that rule governs `Bind`, unrelated here, but keep the API
  surface small and typed).
- **`ErrUnsupported` philosophy**: anything a device/API level cannot support
  returns an error/JSON `{"ok":false,...}` rather than a shim. Guard every new
  Java method for API-level availability (`Build.VERSION.SDK_INT`) and wrap in
  try/catch.
- **Version-specific behaviour** to encode and document:
  - `USE_FULL_SCREEN_INTENT` is restricted on API 34+ to calling/alarm apps —
    check `NotificationManager.canUseFullScreenIntent()`.
  - `ACCESS_BACKGROUND_LOCATION` on API 30+ must be requested **after**
    `ACCESS_FINE/COARSE_LOCATION`; on API 34+ background location needs a
    foreground service with a `location` type and a persistent notification.
  - `SCHEDULE_EXACT_ALARM` is a user toggle (API 31+); `USE_EXACT_ALARM` is
    install-time and alarm-clock-only.
  - `MANAGE_EXTERNAL_STORAGE`, `REQUEST_INSTALL_PACKAGES`,
    `REQUEST_IGNORE_BATTERY_OPTIMIZATIONS` are Special App Access; request via
    the matching `Settings.ACTION_*` with a `package:` data URI.
  - `BIND_SCREENING_SERVICE` is `signature|privileged`; third-party access is via
    `ROLE_CALL_SCREENING`.
- **Events stay statement-safe** (AGENTS.md): the new Java event emitters go
  through `AppkitBridge.emitEvent` / `emitAppEvent`, never raw script
  concatenation.
- **Threading** (AGENTS.md rule 11): every new `AppkitBridge` method that
  touches UI posts to `mainHandler`; bound-service callbacks run on their own
  binder threads and must not touch the UI thread directly.
