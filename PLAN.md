# appkit — Deep correctness & security review, and product-readiness plan

> **Status:** review deliverable. No code is changed by this document.
>
> **Audience:** a `deepseek-flash` agent running under Reasonix, and the
> maintainers. Every finding is written to be acted on directly: severity,
> exact location (`file:line` where relevant), the evidence, the impact, and a
> concrete fix. Read it top-to-bottom; the "closure plan" sections at the end
> turn the findings and the product-readiness gaps into an ordered work list.

## Implementation progress

> Updated as the plan is executed. ✅ = done, 🔄 = in progress, ⬜ = pending.

| Step | Status | Notes |
|------|--------|-------|
| S1 iframe confinement (Android/Windows) | ✅ | Top-frame guard in `initBridgeHead` precedes the session token (covers every backend including Windows WebView2, which uses `AddScriptToExecuteOnDocumentCreated`); Android `documentStartJavaScript` restricted to the app origin; tests added. |
| S2 binding-name hardening | ✅ | Extended `reservedWindowNames` (`__proto__`, `constructor`, `prototype`, `window`, `globalThis`, `toString`, …); JS installs via `Object.defineProperty`; tests added. |
| S3 single-instance hardening | ✅ | Bounded read + connection cap + `SO_PEERCRED`/`LOCAL_PEERCRED` UID check + per-user 0700 fallback dir + socket `0600`. |
| S4 session token fail-closed | ✅ | `randomSessionToken` returns an error instead of a timestamp fallback. |
| S5 128-bit fingerprint | ✅ | `instanceFingerprint` uses `sha256[:16]`. |
| S6 scope symlink/port | ✅ | `resolveScopePath` resolves symlinks on the existing prefix; `normalizedPort` collapses default ports; tests added. |
| C1 typed-nil error | ✅ | `isNilErrorValue` in `wrapBinding`; test added. |
| C2 queue backpressure | ✅ | `workQueue.do` caps at 4096 and rejects excess calls with an error reply. |
| Chat-app closures | ✅ | `onNewIntent` + cold-start deep-link routing (`app:newIntent`), rich notifications (id/channel/group/actions/inline reply, `cancelNotification`/`cancelAllNotifications`, `AppkitNotificationReceiver`), desktop notify click (`Options.OnClick` on the session bus), opt-in FCM push (`push: fcm: true`, `AppkitPushService`, `Android.PushToken()`, `common:push` events), background scheduling (`Android.Schedule`/`CancelSchedule`, `AppkitAlarmReceiver`, `common:schedule`). |
| MCP-gateway closures | ✅ | Accessibility event/state forwarding to Go/JS (`android:accessibilityEvent`, `android:accessibilityState` via JNI exports); UI-tree snapshot + `findNodes` + node actions (`click`/`longClick`/`scroll`/`focus`/`setText`); screenshot capture (`common:screenshot`, Android 11+); `Android.Accessibility*` API; `Android.Tools()` JSON-Schema catalog; `mcp/` stdio JSON-RPC server + `demo/mcpgateway` example. |

**How to execute the remaining steps:** work top-to-bottom through the
"Appendix — how to act on this (ordered)" list. Each batch below was landed as
its own commit; the test/verification used is noted in each commit message.

**Deferred optional items (explicitly out of scope per the plan):**
- C.2 #4 media/voip call path (marked "Optional; scope later").
- D.2 #7 granular accessibility permission scoping (marked "Optional; document
  a scope extension").
- Windows S1 uses the cross-backend top-frame guard rather than migrating to
  the newer WebView2 `AddScriptToExecuteOnDocumentCreatedWithOptions` API,
  avoiding a dependency on an interface version that may not be present at
  runtime.

**Final verification performed (this implementation pass):**
- `gofmt -l .` clean; `go vet ./...` (host, darwin, windows) clean;
  `golangci-lint run ./...` 0 issues (host, darwin, windows); `make
  check-imports` ok.
- `go test -short ./...` green, plus new tests for the init-script frame guard,
  binding denylist, scope port/symlink handling, typed-nil error, same-UID peer
  trust, oversized single-instance message drop, push config/manifest, and the
  MCP server.
- `make cross cross-bsd cross-android cmd-build cmd-vet cmd-test` green.
- Environment note: the unskipped GUI test `TestCreationTimeGeometry` fails on
  this headless host (no window manager; `xvfb-run` unavailable), unrelated to
  these changes.
>
> **Scope reviewed:** the whole repository — the `appkit` core (app/bind/view/
> lib files), the JS bridge, the security model, the `cmd/` packer module, the
> `android/` build tool + embedded Java template, and the `notify`/`tray`/
> `dialog`/`demo` companions. This document also answers two specific questions
> the maintainers asked:
>
> 1. How ready is this package to ship a **state-of-the-art Android chat
>    application** (background push, notifications, etc.)?
> 2. How ready is it to ship a **state-of-the-art Android MCP server / gateway
>    built on the accessibility service**?
>
> Both are answered with a "present / missing" inventory and a concrete
> closure list.

---

## 0. Executive summary

The core is unusually disciplined: the "kind-dispatch only" binding model, the
opt-in layered security surface (CSP, default-deny capabilities, navigation
policy, argument scopes, session token, engine-version floor), the loopback-only
content server, `html/template` (never `text/template`) for `App.FS`, and the
statement-safe script generation are all sound and are the right architecture.
The build matrix, `go vet`, `golangci-lint` and the race detector are green
(verified earlier in this session).

The review found **no remotely-exploitable vulnerability in the shipped
defaults**. The findings below are, in order of importance:

| # | Finding | Severity | Class |
|---|---------|----------|-------|
| S1 | Bridge + session token are injected into **all frames** on Android (and the Windows `AddScriptToExecuteOnDocumentCreated` path), while the Android JS-interface gate checks only the **top-level** document URL — a cross-origin `<iframe>` embedded in the app page can call the full Go binding surface. | **HIGH** | iframe confinement |
| S2 | Binding names allow **prototype pollution / global shadowing**: `__proto__`, `constructor`, `prototype`, `window`, `toString`, `undefined`, … are accepted, and the JS installer uses `holder[leaf] = value` assignment (the `__proto__` setter fires). | MEDIUM | bridge robustness |
| S3 | Single-instance socket: **no peer authentication** + unbounded `io.ReadAll`, with a world-writable `/tmp` fallback. | MEDIUM | local IPC |
| S4 | Session token falls back to a **time-based predictable value** when `crypto/rand` fails. | LOW | defense-in-depth |
| S5 | `instanceFingerprint` truncates SHA-256 to **64 bits**; cross-app collisions cause false "already running" / argument forwarding. | LOW | single-instance |
| S6 | Path/URL scope matching: **symlink TOCTOU** and a default-port matching asymmetry. | LOW | argument scopes |
| C1 | `wrapBinding` returns a **non-nil error for a typed-nil error** return (Go reflection gotcha). | LOW | correctness |
| C2 | `workQueue` has **no backpressure** (unbounded under a burst). | LOW | correctness |
| — | `MainActivity` has **no `onNewIntent`** → notification-tap deep-links never reach Go/JS. | gap | chat-app |
| — | **No FCM / push transport**; only a keep-alive foreground service. | gap | chat-app |
| — | Accessibility service: **`emit()` is a stub**, no UI-tree introspection, no screenshot, no node-level input, no Go↔Java control channel. | gap | MCP gateway |

Part A (security), Part B (correctness) and Part C/D (readiness + closure
plans) follow.

---

## Part A — Security findings

### S1 (HIGH) — Bridge + session token injected into all frames on Android/Windows; Android's origin gate is top-level only

**Location.**
- `android/template/.../MainActivity.java:126-131` — the runtime script (which
  contains `window.__webview__`, the full binding install and
  `window.__appkit_session__`) is registered with
  `WebViewCompat.addDocumentStartJavaScript(webView, runtimeScript, Collections.singleton("*"))`.
  The `"*"` rule means the script runs on **every origin and every frame**,
  including cross-origin `<iframe>`s and later navigations.
- `android/template/.../AppkitJSBridge.java:38-60` — `invoke`/`postMessage`
  gate on `bridge.isOriginAllowed()`, which is
  `AppkitBridge.isOriginAllowed()` (`AppkitBridge.java:237-241`): it tests
  `currentUrl` — the **top-level** document URL — not the calling frame's URL.
- `lib_windows.go:420` — `AddScriptToExecuteOnDocumentCreated` is the legacy
  WebView2 API, which also injects into **all frames** (the newer
  `...WithOptions` variant would allow restricting execution context).

For contrast, the two desktop backends that already confine the bridge are:
- WebKitGTK — `lib_unix.go:1494` `webkitUserScriptNew(..., injectTopFrame, …)`
  (top frame only).
- macOS — `lib_darwin.go:1397` `initWithSource:injectionTime:forMainFrameOnly:`
  with `true` (main frame only).

**Evidence / impact.** On Android, a page served from `https://appkit.localhost/`
that embeds any third-party `<iframe>` (link unfurls, ad slots, embedded
previews, user content) hands that iframe the complete bridge: it gets
`window.__webview__`, the session token, and can call
`__appkitbridge__.invoke(...)`. Because `isOriginAllowed()` checks the top-level
URL (which *is* the app origin), the call passes the Java-side gate; the Go side
(`lib_android.go:600` `onMessage`) then dispatches it, and `sessionOK` passes
because the iframe received the same `window.__appkit_session__`. The iframe can
therefore invoke **every binding granted to the view** — including, in a chat
app, things like `openMessage`, `send`, `readStorage`, `openURL`. The session
token was meant to be a second factor but is itself injected into all frames,
so it does not distinguish a legitimate top-frame caller from a hostile iframe.

This is the strongest finding because it does not require the developer to do
anything wrong beyond embedding iframe content — which is normal in a chat
client.

**Fix (layered).**
1. Android: change the rule to the app origin only —
   `Collections.singleton("https://appkit.localhost")` — so the script never
   runs in a foreign-origin frame. (Do this regardless of the next points.)
2. Android: make the JS-interface gate per-frame. `addJavascriptInterface` does
   not report the calling frame, so the robust approach is to (a) not inject the
   bridge into iframes (point 1) and (b) enforce `frame-src`/`frame-ancestors`
   guidance in the CSP defaults so foreign frames are not loaded at all.
3. Windows: migrate to
   `AddScriptToExecuteOnDocumentCreatedWithOptions` and restrict the execution
   context to the top frame, matching WebKitGTK/macOS.
4. Add a regression test that loads a page containing a cross-origin iframe and
   asserts the bridge is not reachable from inside it (scriptable on WebKitGTK
   via `xvfb-run`; static assertion for Android/Windows template).

---

### S2 (MEDIUM) — Binding names permit prototype pollution and global shadowing

**Location.**
- `bind_core.go:142` `validateBindingName` rejects only NUL, empty dot
  segments, and whitespace.
- `bind_core.go:479` `checkBindTarget` blocks `__webview__`, the `__appkit*`
  prefix, the events global, and `reservedWindowNames` (`bind_core.go:510`).
- `reservedWindowNames` omits `__proto__`, `constructor`, `prototype`,
  `window`, `globalThis`, `undefined`, `NaN`, `Infinity`, `eval`, `Function`,
  `Object`, `Array`, `JSON`, `Math`, `Date`, `RegExp`, `Promise`, `Symbol`,
  `Reflect`, `Proxy`, `WebAssembly`, `WebSocket`, `URL`, `TextEncoder`, `atob`,
  `performance`, `console`, … (`document`, `navigator`, `location`, `history`,
  `fetch`, `crypto` *are* covered).
- `bind_bridge.go:145` (`_bindFunction`) and `bind_bridge.go:229`
  (`onBindValue`) install the leaf with a plain assignment
  `at.holder[at.leaf] = value`; `_holderAt` (`bind_bridge.go:100`) walks
  `holder[seg]` for intermediate segments.

**Evidence.** Verified by a temporary unit probe (removed after): `validateBindingName`
+ `checkBindTarget` both **accept** `__proto__`, `__proto__.polluted`,
`constructor`, `prototype`, `window`, `toString`, `valueOf`, `hasOwnProperty`,
`globalThis`, `undefined`.

**Impact.** `Bind("__proto__.x", v)` walks `_holderAt` into
`window.__proto__` (i.e. `Window.prototype`) and defines `x` on the global
prototype — **prototype pollution**. `Bind("__proto__", v)` with an object value
sets the holder's prototype instead of defining an own property, silently
dropping/mutating state. `Bind("window", v)` / `Bind("toString", v)` overwrite
real browser globals that the page (or any library) relies on.

Because binding names are developer-supplied (not page-controlled) this is not
a direct remote exploit in the default flow — but it is a real hazard whenever
binding names are derived from untrusted or configurable data (a plugin surface,
a data-driven binding registry, an MCP tool that auto-binds tool names), and it
is a correctness trap even for honest use.

**Fix.**
1. Extend `reservedWindowNames` (or add an explicit denylist) with the
   dangerous globals above — at minimum `__proto__`, `constructor`,
   `prototype`, `window`, `globalThis`, `self`(already present), `undefined`,
   `NaN`, `Infinity`, `eval`, and the common built-ins (`Object`, `Array`,
   `Function`, `JSON`, `Math`, `Promise`, `Symbol`, `Reflect`, `Proxy`,
   `WebAssembly`, `URL`, `TextEncoder`, `TextDecoder`, `atob`, `btoa`,
   `performance`, `console`).
2. Defense in depth: install every leaf with
   `Object.defineProperty(at.holder, at.leaf, {value, configurable:true, enumerable:true, writable:false})`
   instead of assignment, so `__proto__` as a key can never trigger the setter.
3. Add unit tests for the denylist and a JS-level assertion that
   `Bind("__proto__.polluted", …)` is rejected at window creation (it should
   fail `App.Show` loudly, per the AGENTS.md rule).

---

### S3 (MEDIUM) — Single-instance socket: no peer auth, unbounded read, /tmp fallback

**Location.** `app_instance_unix.go:87-105` `serveInstanceSocket`.

**Impact.** Any local process that can reach the socket can (a) send a JSON
array that is handed to `App.Exec` — spoofed "second-instance" arguments —
and (b) send an unbounded stream (`io.ReadAll` has no limit) to exhaust memory,
plus one goroutine per connection with no cap. Where `XDG_RUNTIME_DIR` is used
(0700 per user) the blast radius is same-user; but the fallback path
(`runtimeDir()` → `os.TempDir()`) puts the socket in a world-writable directory,
and `net.Listen("unix", sockPath)` creates it with the process umask (not
`0600`, unlike the lock file at `app_instance_unix.go:54`), so **other local
users** can reach it. The predictable socket path also has a classic
`os.Remove(sockPath)` + `listen` symlink race.

**Fix.**
1. Bound the read — `io.LimitReader(conn, maxInstanceMsg)` (e.g. 64 KiB) — and
   cap concurrent connections.
2. Authenticate the peer: enable `SO_PEERCRED` and reject peers whose effective
   UID differs from `os.Getuid()`.
3. For the `/tmp` fallback, create a private per-user directory (`0700`) or
   refuse to fall back (return an error) rather than exposing a world-reachable
   socket; chmod the socket path itself defensively.
4. `signalPeerInstance` should also set a write deadline.

---

### S4 (LOW) — Session token falls back to a predictable value

**Location.** `app_security.go:442-448` `randomSessionToken`.

On `crypto/rand.Read` failure the token becomes `strconv.FormatInt(time.Now().UnixNano(), 16)`,
which is guessable. The token's role is weakened anyway by S1 (it is injected
into all frames), but where it *does* matter it should be unguessable.

**Fix.** Fail closed: return an error from token creation (→ `App.Show` fails)
rather than degrading to a timestamp, or mix `crypto/rand` with a process-local
secret, PID and a monotonic counter so a single-source failure cannot make the
token predictable.

---

### S5 (LOW) — Single-instance fingerprint truncated to 64 bits

**Location.** `app_instance.go:31-34` `instanceFingerprint` uses
`sha256.Sum256(...)[:8]`.

Two distinct app IDs whose first 64 hash bits collide share the same lock/socket
file names, producing a false "another instance is already running" (or, worse,
forwarding arguments to an unrelated app's socket). IDs are developer-chosen, so
likelihood is low, but the lock file lives under a shared `/tmp` and is visible.

**Fix.** Use `[:16]` (128-bit) or the full hash in the file name.

---

### S6 (LOW) — Argument-scope matching: symlink TOCTOU and port asymmetry

**Location.** `bind_core.go:692` `grantAllowsPath` uses `filepath.Abs` +
`filepath.Clean` (lexical only, no symlink resolution); `bind_core.go:810`
`matchURLPattern` port handling.

**Impact.** A path scope `Allow: ["/home/u/docs/**"]` matches
`/home/u/docs/link` even when `link` is a symlink to `/etc` — the scope is a
pre-call gate, and the actual file access happens in the developer's handler, so
a symlink-following handler silently escapes its scope. For URLs, a deny pattern
that names an explicit default port (`https://host:443/**`) does not match the
port-less form `https://host/…` (`cPort == ""` vs `pPort == "443"`), so the
deny can be skirted by dropping the port.

**Fix.** Document these as advisory-scope caveats; optionally resolve
`filepath.EvalSymlinks` on the existing prefix for path scopes, and normalize
explicit default ports to the empty form on both sides of `matchURLPattern`.

---

### S7 (INFO) — Sub-resources are governed by CSP only, not the navigation policy

The native navigation hooks (WKWebView `decidePolicyForNavigationAction`,
WebKitGTK `decide-policy`, WebView2 `NavigationStarting`, Android
`shouldOverrideUrlLoading`) only see top-level navigations. If `Security.Strict`
is on but `Security.CSP` is empty, embedded sub-resources (scripts, iframes,
images) from remote origins are **not** blocked — CSP is the only control. This
is already documented in the `Security` type; flagging it so a chat app (which
must allow only its own media/embed origins) is built with `Strict` + a CSP that
pins `script-src`/`frame-src`/`img-src`.

---

### S8 (INFO) — What is already done right (no action)

- Loopback server binds loopback-only (`app_loopback.go:67-83`) and bounds the
  header read (`maxRequestHeaders`); 405 for non-GET/HEAD; per-response
  `Connection: close`; 3s idle TTL.
- `App.Open` scheme allow-list (`app_core.go:383-398`); external origins handed
  to the browser are pre-normalized (`normalizeOrigin`) and matched exactly.
- `xdg-open`/`ShellExecuteW`/`NSWorkspace` are invoked with the URL as a single
  argument — **no shell**, so no command injection in open/reveal.
- `App.FS` HTML is templated with `html/template` (auto-escape), guarded by
  `TestServeAppFSRendersHTMLTemplates`; template cache is source-compared.
- CSP value is emitted via `jsonQuote` (JSON-escaped) into the meta script, and
  `<`/`>`/`&` are additionally escaped by Go's `json.Marshal` when a script is
  embedded in HTML — no script-tag breakout.
- Pinned WebKitGTK response buffers are released on both the destroy-notify and
  stream-creation-failure paths (`lib_unix.go:877-895`, `lib_unix_pin.go`).
- The Android accessibility service declaration is permission-gated
  (`android/manifest.go:75`) and the keep-alive/boot/accessibility manifest
  pieces only render when their `appkit.yml` key is enabled (avoids the Play
  Protect "App blocked" sideload flag).

---

## Part B — Correctness / robustness findings

### C1 (LOW) — `wrapBinding` yields a non-nil error for a typed-nil error return

`bind_core.go:229-278`: for a function whose error return is a typed nil (e.g.
`(*MyErr)(nil)`), `res[n].Interface()` is non-nil, `v.(error)` succeeds, and the
caller receives a non-nil error. The standard reflection contract can't
distinguish this without an `IsNil()` check. Document it in the binding docs, or
special-case `reflect.Value.IsNil()` for error-typed returns.

### C2 (LOW) — `workQueue` has no backpressure

`bind_core.go:344-369`: `do` appends without bound; under a sustained
page→Go burst the queue grows until the worker catches up (memory). Fine for a
GUI, worth a soft cap + `log` for a chat app under load.

### C3 (INFO) — `filterBindingsForSecurity` aliases the caller's slice

`app_security.go:175` uses `binds[:0]`. It is only ever called on freshly-built
slices, so it is correct today, but the in-place reuse is fragile. Consider
building a fresh slice.

### C4 (INFO) — `replyQueue`/`resolve` vs `stopReplies` ordering is correct

`bind_bridge.go:463-501`: `replyOnce`/`replyStopOnce` are both initialized
idempotently, `enqueue` drops on a closed queue, and `stopReplies` closes
`replyDone`. The destroy-time teardown added in `9143bb6` is sound; no change.

### C5 (INFO) — Windows `revealFile` string-concatenated `/select,"<path>"`

`app_windows.go:292` — a path containing a `"` breaks the quoting (not a shell
injection, since `ShellExecuteW` is used, but an edge case). `App.Reveal`
stats the path first. Low.

---

## Part C — Readiness: state-of-the-art Android chat application

### C.1 What already exists (usable today)

- **Local notifications** — `Android.Notify(json)` → `postNotification`
  (`AppkitBridge.java` ~840-870) with a notification channel and the Android 13+
  `POST_NOTIFICATIONS` runtime-request flow; permission key `notifications`
  (`app_permissions.go:153`).
- **Desktop notifications** — `App.Notify` → `notify` package (DBus →
  `notify-send` → `kdialog` fallback), with icon data, urgency and sound.
- **Keep-alive / background** — `AppkitForegroundService` (data-sync FGS with an
  ongoing notification), wake lock (`AcquireWakeLock`), battery-optimization
  exemption request, and `AppkitBootReceiver` to restart the FGS after boot if
  keep-alive was enabled; `KeepAlive()` bundles these.
- **Secure storage** — `SecureSet/Get/Delete` over `EncryptedSharedPreferences`
  (AES256-GCM, `MasterKey`): suitable for storing the auth/session token.
- **Attachments** — camera capture (photo/video) with FileProvider + Range
  streaming (`serveCaptureFile`), document picker, share chooser, clipboard.
- **Connectivity** — a WebView with a persistent connection can hold a WebSocket
  either in-page or from Go; `NetworkJSON()` reports connectivity.

### C.2 Gaps to close for a "state-of-the-art" chat app

1. **No push transport (FCM or equivalent).** There is no
   `FirebaseMessagingService`, no token registration, no `google-services.json`
   plumbing. The only background wake is the keep-alive foreground service,
   which dies with the process. Reliable delivery while the app is dead needs
   FCM (or a self-hosted long-poll/socket that the OS lets survive — which Doze
   will not, reliably). → *Add an opt-in FCM module: a template
   `FirebaseMessagingService`, token handoff to Go, and a `data`/`notification`
   payload path.*
2. **No notification-tap deep-link.** `AndroidManifest.xml:34` sets
   `launchMode="singleTask"`, but `MainActivity` has **no `onNewIntent`**
   override, so tapping a chat notification re-launches the activity without
   delivering the intent's payload to Go/WebView. → *Add `onNewIntent` + route
   delivery (`bridge.emitEvent("app:launchIntent", …)` or a Go event).*
3. **No notification actions / inline reply.** No `RemoteInput`, no action
   buttons, no per-conversation channels, no `setGroup`/`InboxStyle` batching.
   → *Extend `Android.Notify` (or add `Android.NotifyChannel`/`Android.Notification`)
   to accept actions, reply intents, and grouping.*
4. **No media/voip path.** `FOREGROUND_SERVICE_MEDIA_PLAYBACK` / `PHONE_CALL`
   are in the permission catalog but no service uses them; there is no
   `AudioFocus`/`ConnectionService` surface for calls. → *Optional; scope later.*
5. **No background scheduling.** `SCHEDULE_EXACT_ALARM` exists in the catalog but
   no `WorkManager`/`JobScheduler` surface is wired for periodic sync/retry.
6. **Desktop gap:** `notify` has no user-click callback, so a desktop chat app
   cannot "click notification → focus window". → *Add an action/click callback
   (Linux `default` action via `org.freedesktop.Notifications.ActionInvoked`).*

---

## Part D — Readiness: Android MCP server / gateway via accessibility

### D.1 What already exists

- Accessibility service scaffold `AppkitAccessibilityService` with
  `performGlobalAction` (back/home/recents/notifications/quicksettings/power/
  lock/screenshot) and `dispatchGesture` (tap/swipe/long-press sequences).
- Go API: `Android.PerformGlobalAction`, `Android.DispatchGesture`.
- Permission-gated manifest declaration (`accessibility` key →
  `BIND_ACCESSIBILITY_SERVICE`, `canRetrieveWindowContent`, `canPerformGestures`)
  and a `remote_control` preset bundling the whole surface.
- `Android` already models an extensible "native capability surface"
  (share/haptics/biometrics/sensors/camera/secure storage) — the right seam to
  hang new MCP tools on.

### D.2 Gaps to close for a state-of-the-art MCP server/gateway

1. **The accessibility event stream is a stub — the single biggest gap.**
   `AppkitAccessibilityService.onAccessibilityEvent` builds a JSON object but
   `emit()` (`AppkitAccessibilityService.java:64-68`) is a **no-op**: events
   never reach Go or JS, and the service holds no reference to `AppkitBridge`,
   so there is no channel in either direction. → *Wire a JNI export the service
   calls on connect/event/destroy, and expose a Go `OnAccessibilityEvent`
   (or reuse `OnAppEvent`) plus a way for Go to invoke the service.*
2. **No UI-tree introspection.** No `getRootInActiveWindow()`, no node
   traversal, no `findAccessibilityNodeInfosByText/ViewId`, no
   `ACTION_CLICK`/`ACTION_SET_TEXT`/`ACTION_SCROLL` on nodes. An MCP gateway
   needs a **semantic screen model** and node-level primitives, not just raw
   gestures. → *Add `AccessibilitySnapshot` (node tree → JSON), `FindNodes`,
   `NodeAction` (click/setText/scroll/longClick), and a stable event/diff stream.*
3. **No screenshot capture.** `AccessibilityService.takeScreenshot()` is not
   implemented. → *Add `Android.TakeScreenshot` (gated, optional).*
4. **No text input injection.** Gestures exist but there is no focused-field
   `ACTION_SET_TEXT` path (needed for form filling / chat input automation).
5. **No bi-directional control channel.** The service's static `instance` is
   only reachable from within the service process; Go cannot reach into it.
   → *The service must register a JNI/export entrypoint on `onServiceConnected`
   so `Android.*` can drive it and events flow back, over the same channel.*
6. **No MCP layer (expected, but enable it).** Nothing speaks Model Context
   Protocol. That is an app-level concern, but the package should expose the
   **tool inventory**: a registry that lists the gesture/global-action/node
   primitives with JSON schemas, so an MCP gateway can auto-generate tools.
   → *Add an `Android.Tools()` / schema registry (or document the schema) and a
   worked example MCP server in `demo/` that maps tools → `Android.*` calls.*
7. **Granular permission scoping.** The accessibility service is all-or-nothing.
   A gateway may want per-app tree access, screenshot toggles, and a read-only
   mode. → *Optional; document a scope extension.*

---

## Appendix — how to act on this (ordered)

1. **Land S1 first** (iframe confinement): it is the only HIGH and is cheap —
   change the Android document-start rule to the app origin, migrate Windows to
   the `WithOptions` API, and add a regression test.
2. **S2** (denylist + `defineProperty` install) — small, test-covered change.
3. **S3** (single-instance socket hardening) — peer auth + bounded read + a
   private fallback dir.
4. **S4/S5/S6/C1/C2** — follow-up hardening/correctness, each tiny.
5. **Chat-app closure**: `onNewIntent` deep-link routing → FCM module → rich
   notifications (actions/channels/groups) → desktop click callback.
6. **MCP-gateway closure**: accessibility event/channel wiring → node-tree
   snapshot + node actions + screenshot + text input → tool/schema registry →
   demo MCP server.

Each item above can be its own commit; the current `AGENTS.md` definition of
done (`gofmt`, `go vet` (incl. `GOOS=darwin/windows`), `golangci-lint`,
`go test -race`, `make cross cross-bsd`, `make cross-android`, `make cmd-build
cmd-vet cmd-test`) applies to every one of them.

---

## Verification performed for this review

- Read the full security model (`app_security.go`), binding model
  (`bind_core.go`), JS bridge (`bind_bridge.go`), events (`bind_events.go`),
  content serving (`app_content.go`), loopback server (`app_loopback.go`),
  single-instance (`app_instance*.go`), autostart (`app_autostart.go`), icon
  (`app_icon.go`), core/view (`app_core.go`, `view_core.go`), the Unix engine
  (`lib_unix.go`, `lib_unix_pin.go`), and the Android surface
  (`app_android.go`, `app_permissions.go`, `lib_android.go`, the embedded Java
  template and manifest).
- Traced the enforcement call sites: `bridgeAllowed` → `sessionOK` →
  `checkScope` before dispatch on every backend; `authorizeBind` on live binds;
  `allowNavigation`/`decideNavigation` in native hooks; `buildCSPMetaScript` for
  WebKitGTK.
- Probed the binding-name gap with a temporary unit test (removed afterwards):
  `__proto__`, `__proto__.polluted`, `constructor`, `prototype`, `window`,
  `toString`, `valueOf`, `hasOwnProperty`, `globalThis`, `undefined` all pass
  `validateBindingName` + `checkBindTarget`.
- Confirmed the frame-scope matrix: WebKitGTK `injectTopFrame`, macOS
  `forMainFrameOnly:true` (safe); Windows `AddScriptToExecuteOnDocumentCreated`
  and Android `"*"` rule (all frames).
- The build/test/lint/race gates were all green in this session (recorded in the
  session receipts); no code is changed by this document.
