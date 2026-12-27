# PLAN — Retrofitting a layered security model onto appkit

> Status: implemented. Phases 1–6 are in the tree; implementation notes and the
> deliberate deviations are recorded below.
> Audience: a Reasonix agent (deepseek-flash) maintaining the work. Every section
> names the concrete files, functions and acceptance tests.

## 0.1 Progress tracker

- [x] Phase 1 — Production CSP (config + per-backend emission + demo baseline)
- [x] Phase 2 — Native navigation & origin enforcement (all backends, bridge revocation)
- [x] Phase 3 — Default-deny capability layer (per-window labels, events gating)
- [x] Phase 4 — Declared argument scope validation (path/URL globs)
- [x] Phase 5 — Bridge transport hardening (per-view session token, Android origin gating)
- [x] Phase 6 — Operational hardening (engine version floors, regression tests, docs)

### Implementation notes and deliberate deviations

- **Config surface.** `App.Security` (`Strict`, `CSP`, `DevCSP`, `AllowedOrigins`,
  `Capabilities`, `MinWebViewVersion`) is snapshotted in `appSetup`.
  `View.Label` names the view for capability matching (default `view-N`).
  `app_security.go` holds the policy/resolution logic and shared `webview`
  helpers; `bind_guard.go` holds `RegisterScope` and the scope glob matcher.
  All security enforcement is gated behind `Strict` (or a non-empty `CSP`), so
  the zero value keeps the original permissive behaviour.
- **CSP.** Loopback (`app_loopback.go`), WebView2
  (`lib_windows.go serveWindowsScheme`), and Android
  (`AppkitPathHandler.java`) emit a `Content-Security-Policy` header. WebKitGTK
  custom-scheme responses cannot carry headers, so `lib_unix.go` injects a
  document-start `<meta>` CSP via the existing user-script path (documented
  meta-CSP limitation: no `frame-ancestors`/`report-uri`/`sandbox`). WKWebView
  uses loopback in normal operation and also emits the header on its scheme
  handler as a fallback.
- **Navigation policy.** Native hooks are WebKitGTK `decide-policy`,
  `WKNavigationDelegate` `webView:decidePolicyForNavigationAction:decisionHandler:`
  (new `AppkitNavigationDelegate` class), WebView2 `AddNavigationStarting`
  (`ICoreWebView2NavigationStartingEventArgs`), and Android
  `shouldOverrideUrlLoading` backed by `nativeHandleNavigation`. Disallowed
  navigations cancel and revoke the bridge (`webview.revokeBridge`), which
  clears bindings and Go-side event subscriptions and sets `bridgeOn=false`.
  `AllowedOrigins` are opened with `openExternalURL` and cancelled without
  revocation. `javascript:`/`data:` top-level navigation cancels and revokes.
  Android's Java bridge additionally checks the top-level document origin
  (`AppkitBridge.isOriginAllowed`) on every `@JavascriptInterface` call and
  detaches/re-attaches `__appkitbridge__` around disallowed navigation.
- **Capabilities.** Capability grants filter `App.Bind`/`View.Bind` in
  `applyBindings`; disallowed bindings are never installed. Live `BindBatch`
  calls reject disallowed names via `authorizeBind`. The events bridge is gated
  by an `"events"` grant (or `"*"`); `"*"` grants every binding.
- **Scopes.** `RegisterScope(name, pathArgs, urlArgs)` declares path/URL
  arguments; strict views validate them in `onMessage` before dispatch.
  `$APPCONFIG`/`$APPLOCALDATA`/`$APPDATA` resolve to the app config dir,
  `$APPCACHE` to the app cache dir, plus `$HOME` and `$TMP`. Argument validation
  covers the declared string; handlers remain responsible for symlink/TOCTOU
  resolution.
- **Session token.** A random per-view token is embedded as
  `window.__appkit_session__` in the bridge init script and sent as `session` on
  every bridge call; `onMessage` rejects mismatches. Deviation: the token is
  generated per view and is not rotated on every in-app navigation, because
  foreign navigations revoke the bridge outright and the token is embedded in
  the document-start script registered with the engine.
- **Engine version floor.** `MinWebViewVersion` is enforced on Windows (WebView2
  registry `EBWebView` version) and Android (`WebView.getCurrentWebViewPackage`
  through `nativeGetWebViewVersion`/`getWebViewVersion`); Linux and macOS report
  no cheap engine version and skip the check.
- **Out of scope (unchanged from §9):** iframe isolation/payload encryption,
  automatic CSP nonce/hash generation, cross-origin iframe sandboxing, OS-level
  sandboxing. Same-origin subframes remain trusted app content.
- **Verification.** Unit tests cover validation, capability matching/filtering,
  revocation, navigation decisions, scope globs and checks, CSP header/meta
  emission, session handling, version comparison, and the rendered Android
  template hooks. The demo opts into `Strict: true`, a baseline CSP, and an
  explicit capability grant list under label `main`.

---

## 0. What this document is, and what it is not

This is a **phased retrofit plan** for bringing the mechanism-level security
posture of the reference security model (default-deny IPC ACL, capability scoping, native-layer
origin enforcement, production CSP, bridge hardening, operational verification)
to **appkit**, the Go WebView package in this repository.

It is deliberately scoped to **reasonable wins**. appkit already shares the model's
single most important architectural bet — it runs the **operating system's
WebView** (WKWebView / WebView2 / WebKitGTK / Android System WebView) through
`purego`, never a bundled engine — so that part of the model needs no work.
Several other controls in that model also already exist here in a different shape and
must be preserved, not rewritten. The plan therefore:

- **Takes the wins**: production CSP, native navigation/origin policy,
  per-window default-deny capabilities, path/host argument scoping, Android
  main-frame-only bridge + remove-on-navigation, command-manifest regression
  tests, CSP/console verification, minimum engine-version floors.
- **Does not rewrite**: the kind-dispatched binding surface (`bind_core.go`),
  the declarative `App`/`View` config model, the uniform `app://` origin, the
  per-platform engines. These are load-bearing contracts in `AGENTS.md` and are
  treated as fixed.
- **Defers (explicitly)**: the iframe isolation pattern with an AES-GCM
  payload hook, automatic CSP hash generation for arbitrary user bundles, and
  OS-level sandboxing. Rationale for each deferral is in §9.

The retrofit is organized into **seven phases**, each independently shippable
and revertible, ordered by risk-reduction-per-unit-of-effort. §10 lists the
exact files each phase touches.

---

## 1. Grounding: appkit's current security posture

Before changing anything, the implementing agent must internalize what is
already true, so no control is re-implemented or silently broken.

### 1.1 What appkit already does right (keep intact)

| appkit mechanism | Where | Model-equivalent idea it already covers |
|---|---|---|
| System WebView via `purego`, no cgo on desktop | `lib_{unix,darwin,windows}.go` | "System WebView over bundled engine" — patching velocity |
| Uniform `app://` custom scheme, registered as secure | `app_content.go` (`schemeName = "app"`), `lib_unix.go registerSchemes` | secure, isolated origin |
| COOP/COEP/CORP isolation headers | `app_content.go` constants, `app_loopback.go writeResponse`, `lib_windows.go serveWindowsScheme` | cross-origin isolation / SAB |
| Loopback server refuses non-loopback bind | `app_loopback.go listenLocalServer` | local-only content origin |
| Kind-dispatched bindings, no reflection walking | `bind_core.go newBinding/wrapBinding/planBindings` | typed-ish command surface (no `invoke(method)` into arbitrary Go) |
| Binding-name validation incl. reserved `__webview__`/`__appkit*`/`events` and window built-ins | `bind_core.go validateBindingName/checkBindTarget/checkNestedBindNames/reservedWindowNames` | namespace protection |
| `html/template` (auto-escaping) for `App.FS` HTML | `app_content.go renderTemplate` | output-context escaping |
| Android `setAllowFileAccess(false)` / `setAllowContentAccess(false)` | `MainActivity.java` | file/content access hardening |
| Release binaries already `-ldflags "-s -w"` | `Makefile`, `.github/workflows/ci.yml`, `android/build.go` | stripped release builds |

### 1.2 The gaps this plan closes (mapped to the four trust layers)

| Reference layer / control | appkit gap | Phase |
|---|---|---|
| **L1** CSP | No CSP anywhere. No response header, no `<meta>`, no `App` config | 1 |
| **L1→L2** native origin/navigation enforcement | A view can navigate to `https://evil.example` and **keep its full bridge**. No `decide-policy` (GTK), no `WKNavigationDelegate` policy (macOS), no `AddNavigationStarting` hook (WebView2), no `shouldOverrideUrlLoading` (Android) | 2 |
| **L2** default-deny capability ACL | `App.Bind` is global to every view; `View.Bind` only merges/overrides names. No per-window permission set, no scope | 3, 4 |
| **L3** argument/scope validation | `wrapBinding` decodes JSON + checks arity only. No path/host scope checks | 4 |
| **L2** main-frame-only bridge | Android `addJavascriptInterface("__appkitbridge__")` is exposed to **all frames**; desktop message handlers don't verify origin | 5 |
| **L2** per-session token / transport hook | None | 5 |
| **L4/ops** engine version floors | None (WebView2 registry version is already read for detection, not enforced) | 6 |
| **Ops** command-manifest + CSP + origin regression tests | None | 6 |

### 1.3 Non-negotiables inherited from `AGENTS.md`

Every phase must respect these, or it is a regression:

1. No cgo except the Android JNI bridge; desktop must cross-build `CGO_ENABLED=0`.
2. New root `*.go` files carry an `app_` / `lib_` / `bind_` / `view_` prefix;
   package doc lives on `app_core.go`.
3. Full build matrix (`make cross cross-bsd cross-android cmd-build`) stays green.
4. `App`/`View` stay declarative; settings snapshot on first method call; no
   post-hoc mutation of the runtime scope. **Capabilities and CSP are config,
   not runtime state** — they must be part of the snapshot.
5. Bindings remain kind-dispatched; **no struct walking, no `bind:"…"` tags, no
   reflection-driven capability inference**. Argument scoping is therefore
   declared out-of-band (a registry), never derived from signatures.
6. Uniform `app://` origin and COOP/COEP/CORP stay intact.
7. GUI tests self-skip without a display/engine and are `-short`-skippable.
8. `go test ./...` and `go test -short ./...` stay green.

---

## 2. Target end-state architecture

```
┌────────────────────────────────────────────────────────────────────────────┐
│ L1  WebView content (UNTRUSTED)                                            │
│     App.FS bundle at app:// (or https://appkit.localhost/ / loopback)      │
│     ─ CSP (Phase 1) · navigation/origin policy (Phase 2) · main-frame-only │
│       bridge (Phase 5)                                                     │
├────────────────────────────────────────────────────────────────────────────┤
│ L2  IPC surface (POLICY-ENFORCING)                                         │
│     window label ──▶ capability ──▶ permission (binding name) ──▶ scope    │
│     default-deny when strict (Phase 3) · scope globs (Phase 4)             │
├────────────────────────────────────────────────────────────────────────────┤
│ L3  Privileged Go code (TRUSTED)                                           │
│     typed, kind-dispatched handlers (existing bind_core.go) + declared     │
│     argument scopes (Phase 4) + serial workQueue (existing)                │
├────────────────────────────────────────────────────────────────────────────┤
│ L4  OS (TRUSTED)                                                           │
│     least-privilege OS config · WebView version floors (Phase 6)           │
└────────────────────────────────────────────────────────────────────────────┘
```

The central invariant: **a control belongs at its layer**. Capabilities are an
L2 control (limit what a compromised L1 can reach); they do nothing about an
unsafe handler in L3, so Phase 4's native validation stays mandatory even when
Phase 3 is complete.

---

## 3. Public API surface (new config, backward compatible)

All new config is **opt-in**, so existing applications and the demo keep working
unchanged. Enforcement is gated behind an explicit switch.

### 3.1 `App.Security` (new field on `App`, snapshotted in `appSetup`)

```go
// Security configures appkit's optional hardening surface. The zero value
// preserves the current, permissive behaviour (all App.Bind entries available
// to every view, no CSP). Set Strict to true to enable the default-deny model.
type Security struct {
    // Strict switches on the default-deny capability model. When false,
    // capabilities are ignored and every view may call every binding.
    Strict bool

    // CSP is the production Content-Security-Policy value served to the page.
    // Empty means "do not emit a CSP" (the current behaviour).
    CSP string

    // DevCSP, when non-empty, replaces CSP while Debug is enabled, so HMR /
    // dev builds may relax directives without weakening release builds.
    DevCSP string

    // AllowedOrigins are additional origins (besides app:// and its per-view
    // equivalent) that may load in a view WITHOUT the bridge being revoked.
    // Each is expected to be opened externally by the navigation policy, not
    // navigated in-place; see Phase 2.
    AllowedOrigins []string

    // Capabilities grant bindings to window labels. Consulted only when
    // Strict is true.
    Capabilities []Capability
}
```

Where:
- `snapshotSetup` in `app_core.go` copies `Security` into `appSetup` (value
  copy is fine — slices are read-only after snapshot per the declarative rule).
- The field is added to `App` and to `appSetup`; no other part of the runtime
  needs it except view creation (`showInitialView`) and the engines.

### 3.2 `View.Label` (new field)

```go
type View struct {
    // Label names this view for capability matching. Empty derives a stable
    // default ("view-N" by creation order). Only meaningful with Security.Strict.
    Label string
    // ... existing fields unchanged ...
}
```

The engine already knows its own `id` (`lib_unix.go`/`lib_windows.go`), and
`appRuntime`/`showInitialView` track the view count; the label is resolved at
`App.Show` time and passed into the `webview` handle.

### 3.3 Capability / permission / scope types (new file `app_security.go`)

```go
type Capability struct {
    // Windows matches view labels (glob patterns, e.g. "main", "settings-*",
    // "*"). A view whose label matches nothing has zero access when Strict.
    Windows []string

    // Permissions lists the bindings (and their scopes) this capability grants.
    Permissions []PermissionGrant

    // Platforms optionally restricts the capability to runtime.GOOS values
    // (e.g. "linux", "android"). Empty = all platforms.
    Platforms []string
}

type PermissionGrant struct {
    // Identifier is the dotted binding name, e.g. "fs.readTextFile",
    // "app.openExternal", or "*" for "every binding in App.Bind/View.Bind".
    Identifier string

    // Allow / Deny scope globs for path- and URL-shaped arguments. Deny wins.
    // An empty Allow with a non-empty Deny means "everything except Deny".
    Allow []ScopeGlob
    Deny  []ScopeGlob
}

type ScopeGlob string // e.g. "$APPDATA/**", "$APPLOCALDATA/**, https://*.example.com/*"
```

Binding names are the appkit equivalent of plugin permission
identifiers. There is **no separate reflection registry**: the command universe
is the merged `App.Bind` + `View.Bind` name set, and a capability grants names
from that universe. This keeps rule 6 (kind dispatch) untouched.

Path variables supported by `ScopeGlob` (resolved at match time, Phase 4):

| Variable | Meaning |
|---|---|
| `$APPCONFIG` | per-app config dir (macOS `~/Library/Application Support/<Name>`, etc.) |
| `$APPLOCALDATA` | per-app local data dir |
| `$APPDATA` | user data root |
| `$APPCACHE` | cache dir |
| `$HOME` | user home |
| `$TMP` | system temp |

On Android these resolve to `Context.getFilesDir()` / `getCacheDir()` /
`Environment.getExternalStorageDirectory()` equivalents; resolution happens on
the Go side of the JNI bridge using values the Java host already exposes.

### 3.4 Argument-scope registry (new file `bind_guard.go`)

Because signatures must not be introspected (rule 6), a binding's path/host
arguments are **declared** by the application:

```go
// RegisterScope declares that argument indexes of the named binding are
// path-shaped (PathArgs) or URL/host-shaped (URLArgs) and must satisfy the
// calling view's capability scope. Must be called before App.Show.
func RegisterScope(name string, pathArgs, urlArgs []int)
```

The guard stores `map[string]scopeSpec` in the runtime. Phase 4 uses it to
validate the raw JSON arguments before the handler runs.

---

## 4. Phase-by-phase plan

### Phase 1 — Production Content-Security-Policy (L1)

**Threat.** No CSP today: an XSS, a compromised frontend dependency, or a
navigation bypass can `fetch`/`beacon`/`img` exfiltrate data and drive the
bridge freely.

**Scope.** Opt-in via `App.Security.CSP`. Empty = no header = today's behaviour.
`DevCSP` overrides `CSP` while `Debug` is on.

**Key nuance (appkit-specific, not copy-pasted from another runtime).** appkit's IPC does
**not** ride `fetch`/`connect-src`. The bridge uses native channels —
`window.webkit.messageHandlers.__webview__.postMessage` (WebKitGTK), the
`__webview__` WKScriptMessageHandler (macOS), `window.chrome.webview.postMessage`
(WebView2), and `window.__appkitbridge__.postMessage` / the `@JavascriptInterface`
(Android). CSP cannot gate those channels. Therefore CSP here is
**defense-in-depth against network exfiltration** (`connect-src` restricts
`fetch`/`XHR`/`WebSocket`/`EventSource`/`beacon`), not the primary IPC control —
that role belongs to Phases 2–3. The plan must not claim CSP blocks bridge
calls; it does not.

**Injected-script nuance.** appkit's own bridge/events/region scripts are
installed as native user scripts (`WKUserScript`, WebKitGTK `add_script`,
WebView2 `AddScriptToExecuteOnDocumentCreated`, Android document-start script),
not as inline `<script>` tags, so a production `script-src 'self'` does **not**
break appkit's own wiring. Only the page's own inline/remote scripts are
restricted. This is exactly why the demo (whose `index.html` has no inline
scripts) can run under a strict CSP unchanged.

**Concrete changes (per backend — this is the hard part):**

| Backend | Injection point today | Add |
|---|---|---|
| macOS + `App.HTTP` (loopback) | `app_loopback.go writeResponse` already appends COOP/COEP/CORP | append `Content-Security-Policy: <CSP>` when configured |
| WebView2 (`https://appkit.localhost/`) | `lib_windows.go serveWindowsScheme` already builds a `headers` string | append `Content-Security-Policy` |
| Android (`https://appkit.localhost/`) | `AppkitPathHandler.java handle` already builds a `Map<String,String> headers` | `headers.put("Content-Security-Policy", csp)` (value passed from Go config through the existing `nativeServeAsset` header argument) |
| WebKitGTK `app://` | `lib_unix.go schemeCB` calls `schemeRequestFinish(req, stream, len, mime)` — **no header slot**, and WebKitGTK cannot attach HTTP headers to custom-scheme responses | inject a `<meta http-equiv="Content-Security-Policy" content="…">` into the document head at document-start via the existing `pushUserScript` path |

**WebKitGTK fallback detail (must be documented in the code):** `<meta>` CSP
enforces everything except `frame-ancestors`, `report-uri`, and
`sandbox`. Since appkit's app:// pages have no frame ancestors and no reporting
requirement in scope, meta-CSP is sufficient; the limitation must be written in
a comment so a future `report-uri` request does not silently no-op on Linux.

**Where the CSP string lives:** the value must reach (a) the content server for
loopback (`localServer`/`contentFunc` closure), (b) the Windows scheme handler,
(c) the Android asset path handler (through `nativeServeAsset`'s `jheaders`
parameter or a new config method), and (d) the Unix `pushUserScript`. Simplest
uniform design: store the resolved CSP (CSP or DevCSP, based on `Debug`) on the
`webview` handle at `showInitialView`, next to `eventsGlobal`, and thread it into
each engine. `fsContentFunc`/`contentFunc` stays unchanged; CSP is emitted by
the transport, not by the resolver.

**Suggested baseline for the demo** (added in Phase 1's demo changes, to prove
the path end-to-end):

```
default-src 'self';
script-src 'self';
style-src 'self' 'unsafe-inline';
img-src 'self' data:;
font-src 'self';
connect-src 'self';
object-src 'none';
base-uri 'self';
form-action 'self'
```

(`style-src 'unsafe-inline'` is needed because the drag-region tracker and the
maximize button set inline styles / `cursorStyle.textContent`; `img-src data:`
for any inline images. These are demo-specific; user apps provide their own.)

**Tests / acceptance.**
- Unit: `writeResponse` and `serveWindowsScheme` emit the configured header
  verbatim; empty config emits no header.
- Unit: Android `AppkitPathHandler` header map contains the CSP (Go-side
  generation test, since the Java is template-rendered).
- Demo smoke under `xvfb-run` with CSP set: page loads and the selftest still
  passes (bridge unaffected, no CSP-blocked resources).
- Manual/CI console check (Phase 6 formalizes it).

**Reasonable-win boundary:** we ship the plumbing + demo baseline. Automatic
nonce/hash generation for arbitrary user bundles is **deferred** (§9.4).

---

### Phase 2 — Native navigation & origin enforcement (L1→L2 boundary)

**Threat.** Today a view can navigate anywhere and keep its bridge. This is the
single highest-severity finding in the current codebase and the closest analogue
to the live origin-validation bug class called out in the report.

**Policy (uniform across backends):**
- Allow in-place navigation only to the view's own content origin:
  - `app://` (WebKitGTK), `app://` scheme handler (macOS),
    `https://appkit.localhost/` (WebView2, Android), or the view's loopback
    `http://localhost:<port>` base when `App.HTTP`/macOS is in force.
- Any other target: **cancel in-place navigation** and, if the scheme is
  `http:`/`https:` and the host is in `Security.AllowedOrigins`, hand it to the
  platform's external opener (`App.Open`-equivalent / `shouldOverrideUrlLoading`
  returning true on Android). Otherwise cancel outright.
- On cancel/deny: **revoke the bridge for that view** (clear `bindings`, drop
  `events`, set `bridgeEnabled=false`) so a partially-loaded foreign document
  cannot call Go. This mirrors "navigate away ⇒ no IPC".
- Reject `javascript:` and `data:` top-level navigation unconditionally
  (subresource `data:` is CSP's job, Phase 1).

**Bridge-level defense-in-depth:** `onMessage` (all four engines) additionally
checks the view's current top-level origin against the allowed set before
dispatching. On Linux/Android do **not** use iframe-origin heuristics — check the
**top-level document origin only** (iframe origins are ambiguous there, exactly
as the report warns).

**Concrete per-backend hooks:**

| Backend | Hook to add | Notes / symbols |
|---|---|---|
| WebKitGTK | connect `decide-policy` on the WebKitWebView, inspect `WebKitNavigationPolicyDecision` | `g_signal_connect(view, "decide-policy", …)`; `webkit_navigation_policy_decision_get_navigation_action()`, `webkit_navigation_action_get_request()`, `webkit_uri_request_get_uri()`; then `webkit_policy_decision_ignore()` / `webkit_policy_decision_use()`. Register via `purego.NewCallback`, mirror `loadChangedFn` in `lib_unix.go:505`. |
| macOS | register a `WKNavigationDelegate` implementing `webView:decidePolicyForNavigationAction:decisionHandler:` | mirror the delegate-class pattern at `lib_darwin.go:290–320`; call `decisionHandler(0 /* WKNavigationActionPolicyCancel */)` or `(1 /* Allow */)` on the UI thread. Also `webView:didCommitNavigation:`/`didStartProvisionalNavigation:` update `w.currentOrigin`. |
| WebView2 | subscribe `AddNavigationStarting` | `coreWebView2Vtbl.AddNavigationStarting` slot already exists (`lib_windows.go:121`); add a `comHandler` kind `kindNavigationStarting`, read `ICoreWebView2NavigationStartingEventArgs.GetUri()`, call `Cancel()`, and update `w.currentOrigin`. |
| Android | override `shouldOverrideUrlLoading(WebView, WebResourceRequest)` in the existing `WebViewClient` | return `true` for disallowed external schemes (open system browser), `false` for `https://appkit.localhost/`; on `onPageStarted`/`onPageFinished` update the Go-side current origin via a new JNI call (`nativeOnNavigation(url, isTopLevel)`). Remove `addJavascriptInterface` on disallowed navigation and re-add on allowed (see Phase 5). |

**`currentOrigin` plumbing.** Add `currentOrigin string` + `bridgeEnabled bool`
to each `webview` struct; engines update it in their navigation callbacks, and
`onMessage` gates on it. For WebKitGTK/WKWebView the initial `app://` origin is
known at `Navigate`; WebView2/Android read it from the navigation events.

**Tests / acceptance.**
- `TestNavigationPolicyRejectsForeignOrigin` (per backend, self-skipping without
  the engine): navigate to a disallowed origin, assert `bridgeEnabled == false`
  and the command dispatch no-ops; then `Navigate(appURL)` again and assert the
  bridge is restored.
- `TestJavascriptAndDataURLsRejected`: top-level `javascript:`/`data:` cancelled.
- Android JVM-side/Go-side unit: `shouldOverrideUrlLoading` matrix (host ==
  `ASSET_HOST` ⇒ false; `http(s)` allowlisted ⇒ external open; else cancel).

**Reasonable-win boundary:** we enforce the policy and the origin gate. We do
**not** try to emulate the remote-domain `localhost`-suffix hardening beyond
an exact-scheme+host match — the allowlist is exact, which is the conservative
choice and eliminates the suffix-ambiguity bug class by construction.

---

### Phase 3 — Default-deny capability layer (L2)

**Threat.** Even typed commands are dangerous if every window can call every
command. `App.Bind` is global; `View.Bind` only overrides names.

**Semantics (opt-in via `Security.Strict`):**
- `Strict == false`: capabilities ignored → today's behaviour (no breakage).
- `Strict == true`: a view may invoke a binding only if **some** capability whose
  `Windows` globs match the view's label, whose `Platforms` includes the current
  `runtime.GOOS`, grants the binding name (or `"*"`). No match ⇒ the binding is
  not installed in that view at all (it never reaches `onMessage`).
- `App.Bind` and `View.Bind` remain the *universe* of names; capabilities are a
  *filter* over that universe, applied per view at `App.Show`.
- The events bridge (`eventsBindName` / `__appkit_event__`) is itself a binding
  name and therefore becomes capability-gated too; a view with no grant gets no
  events bridge. This is the honest analogue of gating the events API.

**Where the filter is applied.** The cleanest insertion point is
`showInitialView` in `view_core.go`, between `installEvents` and
`applyBindings`: compute the *allowed* name set for the view and pass it down so
`applyBindings`/`planBindings` skip disallowed names (rather than installing then
rejecting at dispatch, which would still leak existence). Implementation sketch:

```go
allowed := s.allowedFor(label, runtime.GOOS)   // map[string]bool, nil when !Strict
if err := applyBindings(w, cfg.Bind, cloneBinds(view.Bind), allowed); err != nil { … }
```

`allowedFor` lives in `app_security.go`; `applyBindings`/`planBindings` gain an
optional `allowed map[string]bool` parameter (nil ⇒ unfiltered), which is a
small, backward-compatible signature change.

**Live bind/unbind (`View.Bind` after Show).** `webview.Bind`/`Unbind` must also
consult the view's capability; add the `allowed` set to the `webview` handle and
check it in `bindSingle`/`Unbind`/`BindBatch` (or, more simply, in the engine's
`BindBatch`/`Unbind` before mutating `w.bindings`). Reasonable scope: enforce at
install time; document that `App.Bind` is app-wide and `View.Bind` per view.

**Config error handling.** An invalid capability (empty label glob, unknown
platform, malformed glob) fails `App.Show` loudly, following the existing
binding-name-validation philosophy (rule 7). A binding name granted by a
capability but never actually bound is allowed (harmless), but the Phase 6
manifest test warns on it.

**Tests / acceptance.**
- `TestCapabilityDefaultDeny`: with `Strict` and `Capabilities` empty, a view
  has **zero** bindings and the events bridge is absent; every registered name
  is unreachable.
- `TestCapabilityGlobMatching`: `Windows: ["main"]` grants to `main` and not
  `settings`; `"settings-*"` grants to `settings-1`; `"*"` grants to all.
- `TestCapabilityPlatformFilter`: a linux-only capability is inert when
  `runtime.GOOS` differs (test via the pure function, not by cross-running).
- `TestLiveBindRespectsCapability`: binding a disallowed name on a shown view
  returns an error and does not install.
- Existing binding tests keep passing with `Strict == false` (default).

---

### Phase 4 — Argument scope validation (L3)

**Threat.** A capability gates *which* command runs, not *what it touches*. A
`fs.read` bound function that accepts a raw path is still arbitrary-path-read
whenever a capability names it without a scope.

**Model.** Scope validation is opt-in per binding via the explicit
`RegisterScope(name, pathArgs, urlArgs)` registry (Phase 3.4). For a guarded
binding, the dispatch path must, **before** calling the handler, resolve each
declared argument against the calling view's `PermissionGrant.Allow/Deny`
globs. `Deny` wins; a match against `Allow` (or an empty `Allow`) is required;
otherwise the call rejects.

**Where it hooks.** The dispatch is `onMessage → workQueue.do → callBinding`.
Insert the check in `onMessage` (or in `callBinding`'s caller) after the binding
is resolved and before `calls.do`:

```go
if err := w.checkScope(b.name, m.Params); err != nil {
    w.resolve(m.ID, -1, err.Error())   // reject, do not run the handler
    return
}
```

`checkScope` uses the `scopeSpec` for `b.name` (if any), the view's resolved
capability grants, and the `ScopeGlob` matcher with `$VAR` expansion. It parses
`m.Params` once (the args are already `json.RawMessage` after Phase 4 of the
earlier performance work — reuse them, do not re-serialize).

**Glob semantics (keep minimal and testable):**
- Path globs: `**` crosses directories; `*` matches within a segment; trailing
  `/` matches directory contents; expand `$VARS` first; canonicalize with
  `filepath.Clean` but **do not** `EvalSymlinks` blindly at match time (symlink
  resolution belongs in the handler, per rule "resolve symlinks / O_NOFOLLOW"
  from the report — the guard checks the *declared* path, the handler enforces
  the *resolved* path; document both).
- URL/host globs: exact scheme+host+port, `*` wildcard in host labels and path
  segments only; no userinfo; reject non-`http(s)` for URL scopes.

**Reasonable-win boundary.** We validate the **declared** argument strings
against the declared scopes (cheap, deterministic, no I/O). Full symlink/
`O_NOFOLLOW`/TOCTOU defence belongs in each handler and is the application's
responsibility; the plan ships the matcher + a documented helper
(`resolvePathInScope`) the demo can use, but does not rewrite user handlers.

**Tests.**
- `TestScopeGlobPath` / `TestScopeGlobURL`: table-driven matcher cases incl.
  `$VAR` expansion, `Deny`-wins, empty-Allow semantics.
- `TestCheckScopeRejectsOutsideScope`: a guarded binding rejects a path outside
  its grant and resolves normally inside it.
- `TestCheckScopeIgnoresUnguardedBindings`: bindings without a `RegisterScope`
  entry are name-gated only (no regression to Phase 3).

---

### Phase 5 — Bridge transport hardening (L2)

**Threat.** The bridge must not be reachable by every frame, and a per-session
token raises the bar for a forged bridge call after XSS.

**5.1 Main-frame-only / origin-gated bridge.**
- **Android (the real fix).** `addJavascriptInterface` exposes to all frames.
  Mitigate by (a) enforcing the top-level document origin on **every** bridge
  entry in Java — `postMessage`/`invoke` compare `webView.getUrl()` host to
  `ASSET_HOST` before calling native — and (b) **removing** the interface on
  disallowed navigation (`webView.removeJavascriptInterface("__appkitbridge__")`)
  and re-adding only for allowed origins (Phase 2 hook). Document that this
  requires API-level care: `removeJavascriptInterface` is API ≥ 11, fine.
- **Desktop.** The bridge is a `WKScriptMessageHandler` / script-message /
  WebView2 `AddWebMessageReceived`; content scripts run in the main frame.
  Subframes are same-origin (enforced by Phase 1 `frame-src`/`frame-ancestors`
  and Phase 2 navigation policy), so same-origin subframes remain *trusted app
  content*, matching the model's default where the webview content is the app. If an
  app needs a cross-origin iframe, it must be allowlisted and treated as
  untrusted — out of scope for the initial retrofit (defer, §9.5).

**5.2 Per-session bridge token (cheap win, optional).**
- Generate a random token per view at `App.Show` (and regenerate on every
  top-level navigation).
- Inject it as a constant (`window.__appkit_session__`) via the init script.
- The Go `onMessage` rejects any call whose `session` field does not match the
  view's current token.
- **Honest scope note:** the token is readable by any script already in the main
  frame, so it does **not** stop a main-frame XSS — it only stops a **subframe**
  or a **post-navigation leftover context** from calling the bridge. It is a
  hardening layer, not the isolation pattern. Implement as a one-field extension
  of the existing `{id, method, params}` envelope with a fallback (token
  empty = token check skipped) so the change is backward compatible.

**5.3 Isolation hook — DEFERRED.** the iframe + isolation-hook pattern
+ AES-GCM payload encryption is explicitly **out of scope** for this retrofit:
it is weak on Linux/Android (the report's own finding), it is a large rewrite of
the bridge envelope and the Android document-start script, and its marginal
value over Phases 2–4 for a single-window Go app is low. See §9.3.

**Tests.**
- `TestSessionTokenRejectsStaleContext`: bind with token `A`, simulate a call
  with token `B`, assert rejection; token regeneration on navigation invalidates
  old tokens.
- Android unit (JVM): `postMessage` from a non-`appkit.localhost` document is
  dropped before native dispatch.
- `TestBridgeRemovedOnForeignNavigation`: after a disallowed navigation, the
  interface/bridge is absent and restored on `Navigate(app://…)`.

---

### Phase 6 — Operational hardening & verification (L4 + ops)

**6.1 Command-manifest regression test** (analogue of a
command-manifest parity test).
- Enumerate every name in `App.Bind` ∪ `View.Bind` for a test app; assert:
  - with `Strict` and a capability set, every bound name is granted by at least
    one capability (fail loudly otherwise — a silently-ungranted binding is a
    footgun);
  - a view with no matching capability can call nothing;
  - no generic dispatch exists: assert `bind_core.go` dispatches only
    registered binding names (structural test: `binding` kind dispatch has no
    `eval`/`exec`/`call(method)` escape hatch — assert the map lookup is the only
    dispatch path by grepping for reserved method names, or a unit test that an
    unregistered `method` is a no-op in `onMessage`).

**6.2 Origin-enforcement tests** (Phase 2 tests promoted to CI): for each
backend, navigate to a disallowed origin and assert bridge revocation.

**6.3 CSP verification in release mode.**
- Unit-test header emission (Phase 1).
- CI: run the demo under `xvfb-run -a` with CSP enabled and capture console
  output; fail on CSP violation lines. On WebKitGTK enable
  `WEBKIT_DEBUG`/`enable-write-console-messages-to-stdout`; on WebView2 use the
  existing `WEBVIEW2_DEBUG` + DevTools-protocol console capture (only if cheap,
  else a documented manual step). Keep it **reasonable**: the automated
  guarantee is the header/meta emission unit test plus the demo selftest still
  passing; console capture is a smoke check, not a hard gate on every platform.

**6.4 WebView/engine minimum version.**
- Android: `WebViewCompat.getCurrentWebViewPackage()` ≥ a configured floor
  (`Security.MinWebViewVersion`); below floor → refuse to start (or a documented
  degrade callback), never silently run an unpatched engine.
- Windows: the runtime is already located via the registry in
  `lib_windows.go findEmbeddedBrowser/readRegistryString`; add a
  `Security.MinWebView2Version` check with a clear `App.Show` error when below.
- Linux/macOS: OS-managed; document minimum versions in README (no runtime API
  to pin cheaply — do not over-engineer).

**6.5 Audit the Android JNI boundary.**
- Ensure every `@JavascriptInterface` method on `AppkitJSBridge` is a deliberate
  bridge entry (already a small, fixed list: `invoke`, `postMessage`,
  `invokeAsync`, `log`, `platform`, `isDebug`). Audit `AppkitBridge.java` native
  methods for any `Runtime.exec`/reflection dispatch — there is none today; add
  a test/comment asserting the invariant so it stays that way.
- Confirm the Go side of the JNI bridge enforces the same typed-command
  discipline as desktop (`lib_android.go onMessage` already dispatches through
  `w.bindings` — no generic path). Keep it.

**6.6 Release stripping.** Already done: `Makefile`/CI use `-ldflags "-s -w"`,
and `android/build.go` uses `-s -w -buildid=`. This phase only verifies and
documents it; no code change expected.

---

## 7. Backend hook map (single reference table)

| Control | WebKitGTK `lib_unix.go` | WKWebView `lib_darwin.go` | WebView2 `lib_windows.go` | Android `lib_android.go` + `MainActivity.java`/`AppkitBridge.java` |
|---|---|---|---|---|
| CSP (header) | meta-CSP via `pushUserScript` (scheme headers unsupported) | loopback `writeResponse` | `serveWindowsScheme` headers string | `AppkitPathHandler` header map |
| Navigation deny | `decide-policy` signal | `WKNavigationDelegate` `decidePolicyForNavigationAction:` | `AddNavigationStarting` handler | `shouldOverrideUrlLoading` |
| Origin gate | `onMessage` + `currentOrigin` | `onMessage` + `currentOrigin` | `onMessage` + `currentOrigin` | Java `postMessage`/`invoke` host check + `currentOrigin` |
| Bridge revoke | clear `w.bindings`/`events`, `bridgeEnabled=false` | same | same | `removeJavascriptInterface("__appkitbridge__")` |
| Capability filter | `showInitialView` → `planBindings(allowed)` | same (shared `view_core.go`) | same | same |
| Scope check | `checkScope` before `calls.do` | same | same | same |
| Main-frame only | (same-origin subframes trusted) | (same-origin subframes trusted) | (same-origin subframes trusted) | Java origin check + remove/re-add interface |
| Min engine version | document only | document only | `MinWebView2Version` vs registry | `MinWebViewVersion` vs `WebViewCompat.getCurrentWebViewPackage()` |

---

## 8. New files and tests (summary)

New files (respecting the root-prefix rule):
- `app_security.go` — `Security`, `Capability`, `PermissionGrant`, `ScopeGlob`,
  `$VAR` resolver, capability→allowed-name resolver, validation.
- `bind_guard.go` — `RegisterScope`, `scopeSpec`, `checkScope`, path/URL glob
  matcher, session-token check.

Modified files (indicative; final diff may be narrower):
- `app_core.go` — `App.Security`, `appSetup.Security`, `snapshotSetup`.
- `view_core.go` — `View.Label`, `showInitialView` (label resolution, allowed
  filter, token + CSP plumbing onto `webview`).
- `bind_core.go` / `bind_events.go` — `planBindings`/`applyBindings` allowed
  filter; `eventsBindName` gating.
- `app_loopback.go` — CSP header.
- `lib_unix.go`, `lib_darwin.go`, `lib_windows.go`, `lib_android.go` —
  navigation hooks, `currentOrigin`/`bridgeEnabled`, CSP emission, scope/token
  checks in `onMessage`.
- `android/template/.../MainActivity.java`, `AppkitBridge.java`,
  `AppkitPathHandler.java` — `shouldOverrideUrlLoading`, origin check,
  interface remove/re-add, CSP header, min-version.
- `demo/` — enable a baseline CSP + a capability set (strict), so CI exercises
  the model end-to-end.
- `README.md`, `AGENTS.md` — document the new config and the deferrals.

New tests (approximate):
- `app_security_test.go`, `bind_guard_test.go`, `lib_*_test.go` additions,
  `android/` config/render tests, `demo --selftest` unchanged but now runs under
  strict mode.

---

## 9. Explicit scope: do / don't / defer

### 9.1 Will implement (reasonable wins, in order)
1. Opt-in production CSP + demo baseline (Phase 1).
2. Native navigation/origin policy with bridge revocation (Phase 2).
3. Opt-in default-deny per-window capabilities (Phase 3).
4. Declared argument-scope validation for path/host args (Phase 4).
5. Android main-frame-only + remove-on-navigation + per-session token (Phase 5,
   token only; no iframe hook).
6. Command-manifest/origin/CSP/min-version verification (Phase 6).

### 9.2 Will NOT implement (would violate standing contracts)
- Rewriting the kind-dispatched binding surface into typed
  attribute-annotated typed command handlers with reflection-derived schemas (AGENTS
  rule 6).
- A global `invoke(method, args)` removal — appkit never had a generic eval
  bridge, so there is nothing to delete; the plan instead keeps the map-based
  dispatch and gates it.
- Post-hoc mutation of `App`/`View` for runtime capability changes (rule 4).

### 9.3 Defer — iframe isolation + AES-GCM hook
The iframe isolation pattern is the weakest on Linux/Android (the report's own
conclusion), is a large rewrite of the bridge envelope and the Android
document-start script, and adds little over Phases 2–4 for a single-window Go
app. Revisit only if appkit grows multi-webview untrusted-content support.

### 9.4 Defer — automatic CSP nonce/hash generation
Hashing/noncing arbitrary user bundles requires build-tooling integration and
per-framework support. Ship the `Security.CSP` plumbing now; hash/nonce is a
future `cmd`/tooling enhancement.

### 9.5 Defer — cross-origin iframe sandboxing
Same-origin subframes are treated as trusted app content (the model's default
posture). Sandboxing arbitrary third-party iframes is a distinct feature.

### 9.6 Defer — OS-level sandboxing
Out of scope for a WebView wrapper; belongs to packaging (`pack_*`) and platform
manifests, which are separate concerns.

---

## 10. Implementation order & rollback per phase

| Phase | Effort | Risk | Rollback |
|---|---|---|---|
| 1 CSP | S–M | Low (opt-in, header only) | revert header/meta emission; no API surface |
| 2 Nav/origin | M | Med (new native hooks per backend) | each backend hook is isolated; revert per file |
| 3 Capabilities | M | Med (shared dispatch change) | gated behind `Strict`; `false` = old path, revert `planBindings` arg |
| 4 Scope | M | Med | `RegisterScope` is opt-in; unregistered bindings unaffected |
| 5 Token + Android frame | S–M | Low–Med | token empty = skip; Android remove/re-add reversible |
| 6 Verification | S | Low | tests + docs only |

Recommended order is exactly 1→6; each phase lands green on
`gofmt / go vet / golangci-lint / go test -short ./... / make cross cross-bsd
cross-android cmd-build cmd-vet cmd-test` before the next begins, and each gets
its own descriptive commit (one phase per commit where the diff is coherent).

---

## 11. Definition of done (whole retrofit)

- `App.Security` + `View.Label` documented in README and package doc; zero-value
  behaviour unchanged (existing apps and `demo` unaffected until demo opts in).
- Production CSP emitted on all four backends; demo runs strict with no console
  CSP violations.
- A view navigated to a disallowed origin loses bridge access; `javascript:`/
  `data:` top-level navigation rejected.
- With `Security.Strict`, a label matching no capability has zero bindings; the
  command-manifest regression test enforces it.
- Declared path/host arguments are checked against capability scopes; `Deny`
  wins.
- Android bridge reachable only from the appkit origin and only in the main
  document; removed on foreign navigation.
- New tests pass under `go test ./...` and `go test -short ./...` (self-skipping
  GUI tests), plus the full build matrix and `./cmd` module checks from
  `AGENTS.md`.
