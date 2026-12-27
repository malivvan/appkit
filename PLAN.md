# PLAN — Integrate `droidkit` into `appkit` (Android backend + build tool)

> Executor: an agent (e.g. deepseek-flash) running under Reasonix.
> Goal: consume https://github.com/malivvan/droidkit **in its entirety** and make
> all of its code part of `github.com/malivvan/appkit`, so appkit gains a native
> Android WebView backend (a fourth backend alongside darwin/linux+bsd/windows)
> plus the `droidkit` Android build tool. The Android API is shaped to match the
> existing appkit `App`/`View` API as closely as possible, and the number of new
> sub-packages is minimized by merging them.

---

## 0. What this plan produces

After execution, appkit will:

1. **Build** for Android: `GOOS=android CGO_ENABLED=0 go build ./...` (tooling path)
   and, with an NDK, `GOOS=android GOARCH=arm64 CGO_ENABLED=1 … go build ./...`
   (the real JNI path), without breaking any desktop target.
2. **Expose** an `appkit.Android.*` native-feature surface and `appkit.OnAppEvent`
   (ported from `droidkit`), alongside the unchanged desktop `App`/`View` API.
3. **Ship** the `droidkit` CLI as a first-class Android build tool
   (`cmd/droidkit`), backed by **one** new sub-package (`droidkit/`) that merges
   droidkit's `config`, `permissions`, `build`, `toolchain`, `assets` and
   `internal/ui` packages.
4. **Keep** the desktop build matrix (`make cross`, `make cross-bsd`, CI) green and
   the no-cgo / no-`net/http` / no-`crypto/tls` invariants intact everywhere except
   the one deliberate carve-out described in §2.1.

---

## 1. Current state (inventory)

### 1.1 droidkit (`/home/malivvan/projects/droidkit`) — what must be ported

Library (root `package droidkit`):

| File | Role |
|---|---|
| `app_core.go` | `App`/`View`/`appRuntime`, `App.FS` resolver (`serveAsset`, `renderHTML`, `assetMimeType`), `assetOrigin = https://droidkit.localhost`, `State`. |
| `bind.go` | Kind-dispatched bindings (`newBinding`, `wrapFunc`, `asFuncPair`, `validateBindingName`, `bindingSet`), page events (`eventHub`), and the **JS runtime bridge** (`buildRuntimeScript`, `runtimeScriptBase`, `handleRuntimeCall`, `handlePageEvent`, `okEnvelope`/`errEnvelope`). |
| `app_android.go` (`//go:build android && cgo`) | The whole JNI C bridge (`#include <jni.h>`, C helpers, `storeBridgeRef`, `executeJavaScriptOnBridge`), the Go→Java bridge API (`androidBridgeString`, `androidBridgeVoid`, …), `RegisterAndroidMain`, platform hooks, and all `//export Java_com_malivvan_droidkit_DroidkitBridge_native*` functions. |
| `app_android_nocgo.go` (`//go:build android && !cgo`) | Stubs so `GOOS=android CGO_ENABLED=0` builds compile (used by the build tool's overlay/asset steps). |
| `app_stub.go` (`//go:build !android`) | `ErrUnsupported` platform-hook stubs for non-Android. |
| `android_native.go` (`//go:build android`) | `Android` singleton + ~45 native features, `AppEventType`/`OnAppEvent`/`emitAppEvent`/`emitEventToJS`, `permissionManifestName`. |

Build tool + templates:

| Path | Role |
|---|---|
| `config/config.go` | `droidkit.yml` schema, defaults, validation, tiny in-tree YAML parser/writer. |
| `permissions/permissions.go` | permission catalog + presets + manifest XML generation (`UsePermissionsXML`, `UseFeaturesXML`). |
| `build/build.go` | generate Gradle project (template + Go overlay) → NDK compile → Gradle assemble, `FindSDK`/`FindNDK`, `Clean`. |
| `toolchain/toolchain.go` | `doctor` detection, CachyOS/Ubuntu installers, SDK/NDK download+install, env file, udev rules. Uses `net/http` + `archive/zip`. |
| `internal/ui/ui.go` | ANSI terminal styling (NO_COLOR aware). |
| `assets/embed.go` + `assets/android/**` | Embedded Gradle/Java template (fixed Java package `com.malivvan.droidkit.*`), `main_android.go.tmpl` overlay. |
| `cmd/droidkit/main.go` (`//go:build !android`) | CLI: `init perm build pack run dev device logs clean doctor version`. |
| `example/` | Nested Go module (`replace … => ..`), `main.go`, `frontend/index.html`, `droidkit.yml`. |
| `.github/workflows/ci.yml`, `release.yml` | CI + release-on-tag. |
| `README.md`, `AGENTS.md`, `LICENSE` (MIT), `.gitignore`. |

### 1.2 appkit (`/home/malivvan/projects/appkit`) — what exists and is reused

- Root `package appkit`, module `github.com/malivvan/appkit`, Go 1.27.1.
- `App`/`View` structs and `State` already exist and are a **strict superset** of
  droidkit's: `App{Debug, Events, ID, Exec, Name, Icon, Bind, FS, HTTP, Exit, Tray}`
  and `View{Debug, FirstMouse, URL, Ready, Bind, Frame, Width, Height, State}`.
  → **No App/View struct change is needed.**
- Binding model (`bind_core.go`), the generated JS bridge (`bind_bridge.go`,
  `window.__webview__` + `onReply` protocol), page events (`bind_events.go`,
  `window.<events>`), content serving (`app_content.go`, `fsContentFunc` +
  `contentFunc`, origin-agnostic), loopback server (`app_loopback.go`, hand-rolled
  `net`, **no** `net/http`).
- Backends: `lib_darwin.go`, `lib_unix.go` (`//go:build linux || freebsd || netbsd`),
  `lib_windows.go`. Each defines its own `type webview struct` + methods and the
  platform hooks (`ensureInit`, `platformBackend`, `newView`, `pumpUI`, `wakeUI`,
  `setAppIcon`, `openURL`, `revealFile`, …).
- App services: `app_autostart.go` (shared API, no tag), `app_instance.go` (shared
  claim logic, no tag) + `app_instance_unix.go` (`//go:build unix`) + `app_windows.go`.
  Note: Go's implicit `unix` tag **matches `android`**, so `app_instance_unix.go`
  currently compiles on Android — see §6.2.
- Companion sub-packages `dialog/`, `notify/`, `tray/` (each has a `*_other.go`
  that returns `ErrUnsupported` for unsupported platforms — Android falls into
  these automatically). `demo/` desktop showcase.
- `go.mod` deps: `atotto/clipboard`, `godbus/dbus/v5`, `malivvan/purego`, `x/sys`.
- `Makefile` (`cross`, `cross-bsd`, `check-imports`, …), `.github/workflows/ci.yml`.
- `AGENTS.md` hard rules (see §2.1 for the one that must change).

---

## 2. Key decisions & deliberate contract changes

### 2.1 cgo carve-out (REQUIRED, deliberate AGENTS.md rewrite)

droidkit's Android backend is a JNI bridge: `//export Java_com_malivvan_droidkit_…`
symbols in a `-buildmode=c-shared` library. **Go cannot export C-callable symbols
without cgo**, and the Java host (`System.loadLibrary` + JNI `native` methods)
requires them. There is no purego path for "Java calls into Go".

Therefore **hard rule #1 ("No cgo — ever") is amended** to read:

> 1. **No cgo — except the Android JNI bridge.** All *desktop* platform
>    interaction goes through `purego` or existing bindings and cross-builds with
>    `CGO_ENABLED=0`. The single exception is the Android backend
>    (`//go:build android && cgo`), because `//export` JNI symbols have no purego
>    equivalent; it is compiled only by the Android build tool, never on the host.

Everything else in the codebase still cross-builds with `CGO_ENABLED=0`. Update
`AGENTS.md` accordingly (also add the Android backend to its architecture section).

### 2.2 Deep unification: Android is a fourth backend, reusing appkit's bridge

- **Reuse** appkit's `App`, `View`, `State`, `bind_core.go` (kind dispatch +
  validation), `bind_bridge.go` (the `window.__webview__` protocol), `bind_events.go`
  (the `window.<events>` protocol), and `app_content.go` (`fsContentFunc`) **unchanged**.
- **Do not port** droidkit's `bind.go` JS bridge or its `App`/`View`/`State`/`appRuntime`
  duplicatively — those are *subsumed* by appkit's existing equivalents (this is the
  "adjust APIs to match appkit" requirement: the same types/methods on every backend).
- Port the **genuinely Android-only** code: the JNI C bridge, the `Android.*`
  native features, `OnAppEvent`, and the permission catalog.
- The page-side contract on Android is therefore identical to desktop:
  `window.__webview__.post(message)` and `window.__webview__.onReply(id, status, result)`,
  plus `window.<events>.on/off/emit/_dispatch` and the `__appkit_event__` binding.

### 2.3 Package layout (minimize sub-packages)

| New | Kind | Content |
|---|---|---|
| `app_permissions.go` | root file (no build tag) | permission catalog + presets + manifest/feature XML generation (merged from droidkit `permissions/`). Exported with an `AndroidPermission…` prefix. |
| `app_android.go` | root file `//go:build android` | `Android` singleton + native features + `OnAppEvent`; Android app services (`setAppIcon`, `openURL`, `revealFile`, autostart stub, single-instance transport stubs). |
| `lib_android.go` | root file `//go:build android && cgo` | the `webview` engine + JNI C bridge + all `//export` symbols + `RegisterAndroidMain`. |
| `lib_android_nocgo.go` | root file `//go:build android && !cgo` | engine/`webview` stubs for the no-cgo tooling path. |
| `droidkit/` | **one** sub-package | merged `config` + `build` + `toolchain` + `assets` (embed). |
| `droidkit/android/` | embedded template | moved from droidkit `assets/android/**` (Java host + Gradle + wrapper + res). |
| `cmd/droidkit/` | CLI | merged `cmd/droidkit` + `internal/ui` (as `cmd/droidkit/ui.go`). |
| `example/` | nested module | ported example app, imports `github.com/malivvan/appkit`. |

Result: droidkit's 6 build-tool packages (`config`, `permissions`, `build`,
`toolchain`, `internal/ui`, `assets`) collapse to **1 sub-package** (`droidkit/`)
+ the root `app_permissions.go` + `cmd/droidkit`.

### 2.4 Naming / identity

- Module stays `github.com/malivvan/appkit`; every droidkit import path
  `github.com/malivvan/droidkit` → `github.com/malivvan/appkit` (and
  `…/droidkit/permissions` etc. → root appkit or `…/appkit/droidkit`).
- **Java package/classes stay `com.malivvan.droidkit.*`** so JNI symbols remain
  stable; only `applicationId` is templated (unchanged from droidkit).
- CLI binary name stays `droidkit`; commands unchanged
  (`init perm build pack run dev device logs clean doctor version`).
- The runtime "origin" stays `https://droidkit.localhost/` on Android (WebViewAssetLoader
  requires https), but appkit's `app://` URLs must also work (rewritten to that origin).

### 2.5 "Build tool is only needed for Android"

- `cmd/droidkit` is `//go:build !android` and lives in its own package; it is never
  imported by the appkit library.
- `droidkit/` and `cmd/droidkit` are plain host-side stdlib Go — they compile on the
  host but do not require the NDK/JDK/Gradle/adb to *build*; those are only needed to
  *run* `droidkit build`/`doctor`.
- The appkit core never imports `droidkit/`, so desktop `go build ./...` /
  `go test ./...` / `make cross` are untouched.
- All Android-specific runtime files are `//go:build android` so desktop builds are
  byte-for-byte unaffected except the tiny shared-file edits in §6.

---

## 3. Target file map (droidkit → appkit)

| droidkit file | destination | notes |
|---|---|---|
| `permissions/permissions.go` | `app_permissions.go` (root) | rename types/funcs with `AndroidPermission` prefix; drop `package permissions`; keep catalog+presets+XML generators. |
| `app_android.go` | `lib_android.go` (cgo) | keep the C preamble + `//export` set verbatim (Java names unchanged); replace the platform-hook bodies that droidkit stubbed with the appkit `webview`-engine implementations (see §6.3–6.5). |
| `app_android_nocgo.go` | `lib_android_nocgo.go` | port as-is (stubs), adapted to appkit's hook names. |
| `app_stub.go` | **dropped** | non-Android desktop already has real hooks; Android needs no `!android` stub. |
| `app_core.go` (android bits) | `lib_android.go` | `assetOrigin`/`defaultURL` kept; `serveAsset`/`renderHTML`/`assetMimeType` **dropped** in favor of appkit's `fsContentFunc` + `contentTypeByName`. |
| `bind.go` | **dropped** (subsumed) | behavior covered by appkit `bind_core.go`/`bind_bridge.go`/`bind_events.go`. |
| `android_native.go` | `app_android.go` | `Android` singleton + features + `OnAppEvent`; `permissionManifestName` → root `AndroidPermissionLookup`. |
| `config/config.go` | `droidkit/config.go` | import root appkit for permission normalize (or move `Normalize` to root and call it). |
| `build/build.go` | `droidkit/build.go` | update embed path `android` → `android` under new dir; import root appkit for permission XML. |
| `toolchain/toolchain.go` | `droidkit/toolchain.go` | **remove `net/http`** (use `curl`/`wget` via `os/exec`); **remove `internal/ui`** (return plain data/errors). |
| `assets/embed.go` + `assets/android/**` | `droidkit/assets.go` (`//go:embed android`) + `droidkit/android/**` | move tree verbatim (binary files incl. `gradle-wrapper.jar`, `gradlew`, icons). |
| `internal/ui/ui.go` | `cmd/droidkit/ui.go` | move verbatim (still `package main`). |
| `cmd/droidkit/main.go` | `cmd/droidkit/main.go` | rewrite imports to `…/appkit/droidkit` + root appkit for permissions; keep commands/flags. |
| `example/**` | `example/**` | `go.mod` → `module github.com/malivvan/appkit/example`, `replace … => ..`; imports → appkit. |
| `.github/workflows/*` | merge into `.github/workflows/ci.yml` | add android build-matrix step (§8). |
| `README.md`/`AGENTS.md` | merge into appkit `README.md`/`AGENTS.md` | add Android + build-tool sections. |
| `.gitignore` | merge | add `*.apk`, `*.so`, `build/android/`, `bin/`, `example/example`, `.droidkit/`. |

---

## 4. API alignment spec (the contract to hit)

On **Android** (and only Android), the appkit surface behaves as follows. Everything
not listed keeps the exact desktop signature (same types, so parity is automatic).

| appkit API | Android behavior |
|---|---|
| `App.Show(v *View) error` | first view: create the engine (registers as the active view), inject init+bind+events scripts, remember `v.URL`. Second view: return `ErrMultipleViews`. |
| `App.Wait() error` | blocks until `App.Quit()` or the Activity finishes (`nativeShutdown` → `signalExit`). |
| `App.Quit()` | `signalExit()` + tell Java to finish the Activity. |
| `App.Notify/Copy/Paste` | Notify → `Android.Notify`; Copy/Paste → Android clipboard via JNI if implemented, else `ErrUnsupported` (see §7.4). |
| `App.Open(rawurl)` | `Android.OpenURL` (system browser). |
| `App.Reveal(path)` | `ErrUnsupported`. |
| `App.Backend()` | `"android"`. |
| `App.FS` | served in-process at `https://droidkit.localhost/` via `WebViewAssetLoader` → JNI → `fsContentFunc` (templating + MIME preserved). |
| `App.HTTP` | ignored (asset loader already in-process). |
| `App.Tray` | `tray.Set` returns `tray.ErrUnsupported` (via `tray_other.go`). |
| `App.ID`/`App.Exec` (single instance) | no-op: Android guarantees one process per app (see §6.2). |
| `Autostart` | `ErrUnsupported`. |
| `View.On(name, fn func(args ...json.RawMessage)) (cancel func())` | exact appkit signature; page→Go events over the `__appkit_event__` binding. |
| `View.Off(name)`, `View.Emit(name, data ...any) error` | exact appkit signatures. |
| `View.Eval(js)` (no return), `View.Navigate(url)` | exact appkit signatures; `Eval` → JNI `executeJavaScript`; `Navigate` maps `app://…` → `https://droidkit.localhost/…` then tells Java to load. |
| `View.Window(func(unsafe.Pointer))` | passes `nil` (no native window handle on Android) — document this. |
| `View.Close/Show/Hide/Focus/Raise/Maximize/Minimize/Unminimize/Unmaximize` | no-ops (single fullscreen Activity). |
| `View.Maximized()` | `false`. |
| `View.Dialog(opts)` | `ErrUnsupported`. |
| `View.State`, `View.Frame`, `View.Width/Height`, `View.FirstMouse` | accepted, no-ops (API parity). |
| `View.Ready` | called once on first `onPageFinished`. |
| **NEW** `appkit.Android.*` | `Share, OpenURL, SetKeepAwake, SetTorch, SafeAreaJSON, SetBrightness, BrightnessJSON, AppInfoJSON, SetOrientation, OrientationJSON, SetStatusBar, BiometricAuthenticate, Notify, SecureSet/Get/Delete, Haptic, GetLocation, SetMotion, SetProximity, Speak, StopSpeak, StorageJSON, StoragePath, PowerJSON, NetworkJSON, SetKeyboardWatch, SetScreenProtect, CapturePhoto, CaptureVideo, StartForegroundService, StopForegroundService, AcquireWakeLock, ReleaseWakeLock, RequestIgnoreBatteryOptimization, IsIgnoringBatteryOptimizations, KeepAlive, PerformGlobalAction, DispatchGesture, CheckPermission, RequestPermission, RequestPermissions` (exact droidkit set). |
| **NEW** `appkit.OnAppEvent(t AppEventType, cb func(map[string]any)) func()` | exact droidkit signature. |
| **NEW** `appkit.ErrUnsupported`, `appkit.ErrMultipleViews` | exported sentinels (root). |
| **NEW** permission helpers | `AndroidPermissionLookup`, `AndroidPermissionCatalog`, `AndroidPermissionPresets`, `AndroidPermissionUseXML`, `AndroidPermissionUseFeaturesXML`, `AndroidPermissionNormalize`, … (see §6.1). |

---

## 5. Execution phases (follow in order; verify each gate before moving on)

### Phase 0 — Spike & risk check (do this FIRST)

1. Create a scratch branch, do nothing else:
   ```bash
   cd /home/malivvan/projects/appkit
   git checkout -b feat/droidkit-integration
   ```
2. Prove the host still builds and the Android no-cgo path compiles *today* (baseline):
   ```bash
   go build ./... && go vet ./... && go test ./...
   GOOS=android CGO_ENABLED=0 go build ./...   # expect FAILURE before the work; record the exact errors
   ```
3. Check the Android dependency-risk list (§7.4), especially:
   - `GOOS=android CGO_ENABLED=0 go list ./...` to see which packages fail to resolve
     an android build (candidate: `atotto/clipboard` via `app_core.go`, and
     `golang.org/x/sys`/`godbus` transitively). Record what must be gated.
4. Fix each build failure in the *minimal* way documented in §7.4 (gate the offending
   `App` method behind `!android` and add an android stub returning `ErrUnsupported`).
   Re-run step 2 until `GOOS=android CGO_ENABLED=0 go build ./...` passes.

**Gate:** host build/test green AND `GOOS=android CGO_ENABLED=0 go build ./...` green.

### Phase 1 — Contract + docs skeleton

1. Amend `AGENTS.md`: rule #1 cgo carve-out (§2.1); add Android to architecture +
   build matrix sections; add the `droidkit` build-tool note.
2. Add `ErrUnsupported` and `ErrMultipleViews` to `app_core.go` (or a small
   `app_errors.go` — must use an `app_` prefix per rule #2).
3. Merge `.gitignore` entries (§3).
4. `go mod tidy` (no new deps expected).

**Gate:** `gofmt -l .` empty; `go build ./...`; `go vet ./...`.

### Phase 2 — Permission catalog (`app_permissions.go`, root)

Port `permissions/permissions.go` with these renames (prefix everything):

- `Protection` → `AndroidPermissionProtection`; constants `Normal/Dangerous/Signature/Special` → `AndroidPermissionNormal/Dangerous/Signature/Special`.
- `Entry` → `AndroidPermissionEntry`; `Permission` → `AndroidPermission`; `Preset` → `AndroidPermissionPreset`.
- Functions: `Catalog→AndroidPermissionCatalog`, `Lookup→AndroidPermissionLookup`, `DefaultKeys→AndroidPermissionDefaultKeys`, `KnownKey→AndroidPermissionKnown`, `Normalize→AndroidPermissionNormalize`, `HasKey→AndroidPermissionHas`, `Add→AndroidPermissionAdd`, `Remove→AndroidPermissionRemove`, `Presets→AndroidPermissionPresets`, `LookupPreset→AndroidPermissionLookupPreset`, `ExpandPreset→AndroidPermissionExpandPreset`, `UsePermissionsXML→AndroidPermissionUseXML`, `UseFeaturesXML→AndroidPermissionUseFeaturesXML`.

Keep the catalog + `defaultKeys` + presets **verbatim** (data must match droidkit exactly).
Export the internal `expand` as `AndroidPermissionExpand(keys) ([]AndroidPermissionEntry, error)`
(both the runtime `CheckPermission` and the build tool need it).
`go build ./...` must stay green (this file has no build tag and no deps).

**Gate:** port droidkit's `permissions_test.go` → `app_permissions_test.go`, adapt names,
`go test ./...` green.

### Phase 3 — Android backend (root files) — the core

This is the largest phase; split into sub-steps and do not merge until each compiles.

#### 3.1 `lib_android.go` (`//go:build android && cgo`)

Port droidkit's `app_android.go` **verbatim first** (C preamble, C helpers, the Go→Java
bridge funcs, `RegisterAndroidMain`, and every `//export`). Then make these changes:

- Keep the `//export` function set and Java class names **identical** (`Java_com_malivvan_droidkit_DroidkitBridge_native*`).
- **Content**: replace `nativeServeAsset`'s body to call the active view's `serve`
  contentFunc (from appkit's `fsContentFunc`), i.e. build a `contentRequest{Method,
  URL: assetOrigin+path, View: firstView}` and call `invokeContentFunc(w.serve, req)`;
  return `resp.Body` bytes. Keep `nativeGetAssetMimeType` but route it to appkit's
  `contentTypeByName(path)`.
- **Scripts**: `nativeGetRuntimeScript` returns the concatenation of the active view's
  injected scripts (init bridge + events + bind + live-bind) — see §6.5.
- **Messages**: `nativeHandleMessage`/`nativeHandleRuntimeCall` feed appkit's
  `w.onMessage(body)` (the `{id,method,params}` protocol), not droidkit's `__dk` protocol;
  appkit's `w.resolve` replies via `executeJavaScript("window.__webview__.onReply(...)")`.
- **Lifecycle exports** (`nativeOnPageFinished`, `nativeOnStart`, …) call the appkit
  equivalents: `nativeOnPageFinished` → `w.markReady()` (+ `v.Ready`), lifecycle events →
  `emitAppEvent(...)`.
- **`nativeShutdown`** → `activeRuntime.Load().signalExit()`.
- Define the platform hooks + `webview` engine per §6.3/§6.4.

#### 3.2 `lib_android_nocgo.go` (`//go:build android && !cgo`)

Port droidkit's `app_android_nocgo.go` (bridge stubs + `RegisterAndroidMain`), plus
the same platform-hook signatures returning errors (so `GOOS=android CGO_ENABLED=0`
compiles). `newView` returns `ErrUnsupported`; `ensureInit`/`pumpUI`/`wakeUI`/`setAppIcon`/
`openURL`/`revealFile` are stubs.

#### 3.3 `app_android.go` (`//go:build android`)

Port droidkit's `android_native.go` (the `Android` singleton + all methods + `OnAppEvent`
+ `emitAppEvent`/`emitEventToJS` + `AppEventType` constants) **verbatim**, then:
- `permissionManifestName` → use root `AndroidPermissionLookup`.
- Add Android app services: `setAppIcon(png, name) error { return nil }`,
  `openURL(rawurl) error { Android.OpenURL(rawurl); return nil }`,
  `revealFile(path) error { return ErrUnsupported }`,
  `autostartInstall/Uninstall` returning `ErrUnsupported`,
  single-instance transport stubs `acquireInstanceLock`/`sendInstanceMessage` (§6.2).

#### 3.4 Small shared-file edits (non-Android files, see §6.2)

- `app_instance_unix.go`: change `//go:build unix` → `//go:build unix && !android`.
- Any `App` method gating from Phase 0.

**Gate:** host build/test green; `GOOS=android CGO_ENABLED=0 go build ./...` green;
`gofmt -l .` empty.

### Phase 4 — Build tool (`droidkit/` package + `cmd/droidkit`)

1. `mkdir droidkit`; move `assets/android/**` → `droidkit/android/**` (keep binary
   files; re-`chmod +x` the `gradlew` after move, and preserve it in git — see §7.2).
2. `droidkit/assets.go`: `package droidkit`; `//go:embed android`; `var Android embed.FS`.
3. `droidkit/config.go`: port `config/config.go`; `permissions.Normalize` →
   `appkit.AndroidPermissionNormalize` (import `github.com/malivvan/appkit`).
4. `droidkit/build.go`: port `build/build.go`; `permissions.UsePermissionsXML/UseFeaturesXML`
   → root `AndroidPermissionUseXML/UseFeaturesXML`; embed walk base stays `"android"`.
5. `droidkit/toolchain.go`: port `toolchain/toolchain.go` with:
   - **remove `net/http`**: rewrite `downloadCmdlineTools` to shell out —
     `curl -fL --retry 3 -o <tmp>.zip <url>` with fallback `wget -q -O <tmp>.zip <url>`
     (check `exec.LookPath`); keep the `archive/zip` extraction.
   - **remove `internal/ui`**: drop `ui.Step/Info/Success/Dim` calls — return plain
     values/errors and let the CLI print (or `fmt.Fprintln(os.Stderr, …)` at most).
6. `cmd/droidkit/ui.go`: move `internal/ui/ui.go` verbatim (change `package ui` → `package main`).
7. `cmd/droidkit/main.go`: port the CLI; imports `github.com/malivvan/appkit/droidkit`
   and `github.com/malivvan/appkit` (for the permission helpers it calls — replace
   `permissions.*` with `appkit.AndroidPermission*`). Commands/flags unchanged.
8. Port droidkit's tests: `config_test.go`, `build_test.go`, `toolchain_test.go`,
   `permissions_test.go` (→ root), `ui_test.go` (→ `cmd/droidkit`), `main_test.go`.
9. Run:
   ```bash
   go build ./... && go vet ./... && go test ./...
   go run ./cmd/droidkit version
   go run ./cmd/droidkit doctor          # toolchain status only (no sudo)
   ```

**Gate:** `go test ./...` green; `make check-imports` green (proves `net/http`/`crypto/tls`
are gone — §6.6).

### Phase 5 — Java/asset template + example

1. Keep `droidkit/android/**` Java/Gradle files **byte-identical** except the small
   JNI-protocol change in §6.5 (add one `@JavascriptInterface` `postMessage` method +
   route `nativeHandleMessage` → appkit `onMessage`/`resolve`). Java package stays
   `com.malivvan.droidkit.*`; `main_android.go.tmpl` now imports `github.com/malivvan/appkit`
   and calls `appkit.RegisterAndroidMain(main)`.
2. Port `example/`:
   - `example/go.mod`: `module github.com/malivvan/appkit/example`, `go 1.27.1`,
     `require github.com/malivvan/appkit v0.0.0`, `replace github.com/malivvan/appkit => ..`.
   - `example/main.go`: import `github.com/malivvan/appkit`; drop `droidkit.` qualifiers.
   - Keep `example/frontend/index.html` + `example/droidkit.yml` (adjust `permissions`
     keys — they are unchanged from droidkit).
   - **Do not commit** `example/example` (the compiled binary) — add to `.gitignore`.
3. `cd example && go build ./...` (nested module).

**Gate:** example module builds; `go test ./...` (root) still green.

### Phase 6 — Makefile / CI / build matrix

1. `Makefile`:
   - add `cross-android` target: `CGO_ENABLED=0 GOOS=android go build ./...`
     (the no-cgo tooling path — the only Android check that runs without an NDK).
   - add it to `all`/`cross` as appropriate, but keep `cross`/`cross-bsd` for the
     desktop matrix unchanged (Android NDK builds are the CLI's job, not `make`'s).
   - keep `check-imports` as the full `./...` gate (it must pass because §4 removed
     `net/http`; if you added any forbidden import anywhere, fix it).
2. `.github/workflows/ci.yml`:
   - add a step/job: `GOOS=android CGO_ENABLED=0 go build ./...` and
     `GOOS=android $(go env GOPATH)/bin/golangci-lint run ./...` (lint the android
     no-cgo path).
   - keep the existing desktop matrix jobs.
3. Optionally port droidkit's `release.yml` (publish `droidkit` binary on `v*` tags)
   — mark as follow-up if the user wants separate CLI releases.

**Gate:** `make all`, `make cross cross-bsd`, `make check-imports`, `make js-check`.

### Phase 7 — Docs & final verification

1. `README.md`: add "Android (droidkit backend)" + "Build tool" sections (ported from
   droidkit's README: quick start, `droidkit.yml`, permissions, `Android.*` reference,
   CLI reference, Samsung Galaxy A16 notes).
2. Final definition-of-done (§9).

---

## 6. Detailed implementation notes (the tricky parts)

### 6.1 Permission catalog location rationale

The runtime (`Android.CheckPermission`/`RequestPermission`) needs the catalog, so it
must live where both the runtime (root) and the build tool (`droidkit/`) can reach it.
Placing it in root (`app_permissions.go`, no build tag) means:
- root runtime uses it directly (no import),
- `droidkit/` imports root for the XML generators,
- root never imports `droidkit/` → no cycle, and the build tool stays optional.

### 6.2 Single-instance on Android

- `app_instance.go` (no tag) defines `claimPrimaryInstance` and calls
  `acquireInstanceLock`/`sendInstanceMessage`, which today come from
  `app_instance_unix.go` (`//go:build unix`, **matches android**) — flock + unix socket.
- Change `app_instance_unix.go` tag to `//go:build unix && !android`.
- Add to `app_android.go`:
  ```go
  func acquireInstanceLock(id string, onMessage func([]string)) (*instanceGuard, error) {
      return &instanceGuard{}, nil // Android: one process per app; nothing to claim
  }
  func sendInstanceMessage(id string, args []string) error { return nil }
  ```
  (mirror the exact signatures in `app_instance_unix.go`/`app_windows.go`).

### 6.3 Android platform hooks (in `lib_android.go` + `lib_android_nocgo.go`)

| hook | Android (cgo) | Android (nocgo) |
|---|---|---|
| `ensureInit() error` | `nil` (engine loaded by Java `System.loadLibrary`) | `nil` |
| `platformBackend() string` | `"android"` | `"android"` |
| `newView(v, serve) (*webview, error)` | build `webview`, inject scripts, register active view; 2nd call → `ErrMultipleViews` | `ErrUnsupported` |
| `pumpUI()` | block on a wake channel (§6.4) | `select{}` |
| `wakeUI()` | non-blocking signal to wake channel | no-op |
| `setAppIcon(png, name) error` | `nil` (icon is the APK launcher icon) | `nil` |
| `openURL(raw) error` | `Android.OpenURL(raw); return nil` | `ErrUnsupported` |
| `revealFile(p) error` | `ErrUnsupported` | `ErrUnsupported` |

### 6.4 The Android `webview` engine (in `lib_android.go`)

`type webview struct` must carry **every field shared files reference**:
`bindings map[string]binding`, `userScriptSrcs []string`, `events *events`,
`eventsGlobal string`, `onReady func()`, `onReadyFired bool`, `serve contentFunc`,
`contentBase string`, `transient *localServer`, `mu sync.Mutex` (+ Android-only state
as needed). Implement:

- `Init(js string)` / `pushUserScript(src string)` → append to the active view's
  script buffer (returned by `nativeGetRuntimeScript` at document start).
- `Bind(name string, vals ...any) error` / `BindBatch([]bindItem) error` / `Unbind(name) error`
  → store into `w.bindings` (same logic as `lib_unix.go`), then:
  - for a fresh page: `pushUserScript(buildBindScript(w.bindingEntries()))`,
  - for live bind/unbind: `Eval(buildLiveBindScript(…))` / `Eval(buildLiveUnbindScript(name))`.
- `Eval(js string)` → `executeJavaScript(js)` (JNI, thread-safe).
- `Dispatch(f func())` → `f()` (JNI `executeJavaScript` attaches the thread itself; the
  shared `workQueue` already serializes page→Go calls).
- `Navigate(url string)` → rewrite `app://…` via `resolveAppURL(assetOrigin, url)`, then
  tell Java to load (add a Java `loadURL(String)` bridge method, or fall back to
  `Eval("location.replace("+jsonQuote(url)+")")`).
- `Window() unsafe.Pointer` → `nil`.
- `Focus/Raise/Show/Hide/Maximize/Minimize/Unminimize/Unmaximize` → no-ops.
- `Maximized()` → `false`. `Dialog(opts)` → `ErrUnsupported`.
- `markReady()` → shared behavior (call `v.Ready` once), invoked from `nativeOnPageFinished`.
- `Close()`/`Terminate()`/`Destroy()` → no-ops (the Activity owns the WebView).

**`pumpUI`/`wakeUI` blocking:** appkit's `Wait` is `for exitFlag == 0 { pumpUI() }`.
Use a package-level `var androidWake = make(chan struct{}, 1)`:
- `pumpUI()` → `<-androidWake` (blocks; no busy loop).
- `wakeUI()` → `select { case androidWake <- struct{}{}: default: }`.
- `nativeShutdown` → `activeRuntime.Load().signalExit()` (sets `exitFlag` + `wakeUI`),
  so `Wait` unblocks and sees `exitFlag == 1`.

### 6.5 JS bridge mapping (Android transport) — the key integration point

appkit's bridge (`bind_bridge.go`) injects `window.__webview__` whose `post(message)`
evaluates a backend-supplied `postFn`, and replies via `window.__webview__.onReply(id,
status, result)`. On Android the transport is the `@JavascriptInterface`
`window.droidkit`:

1. **Injection**: `nativeGetRuntimeScript()` (Java calls it at document start) returns
   the active view's concatenated scripts: `buildInitScript(bridgePostFn)` +
   `buildEventsScript(eventsGlobal)` + `buildBindScript(entries)` (in that order).
   `bridgePostFn` (an expression evaluated with `message` in scope):
   `return window.droidkit.postMessage(message);`
2. **Java side**: add to `DroidkitJSBridge`:
   ```java
   @JavascriptInterface
   public void postMessage(final String message) {
       bridge.handleMessage(message);   // → nativeHandleMessage → Go onMessage
   }
   ```
   and in `DroidkitBridge` keep `nativeHandleMessage(String)` (already present) but make
   the Go side call `w.onMessage(message)` **instead of** returning a JSON envelope.
   (The existing `invokeAsync`/`_droidkitAndroidCallback` plumbing can be left unused or
   deleted — do not rename the Java class or the remaining `native*` symbols.)
3. **Go side**: `onMessage(body string)` parses `{id, method, params}` exactly like
   `lib_unix.go:1399`; dispatch is appkit's existing path (bindings via `callBinding`,
   events via the `__appkit_event__` binding). `resolve(id, status, result)` does
   `executeJavaScript(fmt.Sprintf("window.__webview__.onReply(%s, %d, %s)", jsonQuote(id), status, jsonQuote(result)))`.
4. **Net effect**: no port of droidkit's `bind.go`/`__dk`/`__event__` protocol; the page
   gets the exact desktop binding/events semantics (freeze, getter/setter/accessor
   dispatch, unawaited-rejection rethrow) with zero page changes for desktop-authored apps.

### 6.6 `net/http` / `crypto/tls` invariant

appkit's `make check-imports` forbids `net/http` and `crypto/tls` across `./...`.
droidkit's `toolchain.go` uses `net/http` to download command-line tools. **Fix by
shelling out** (`curl`/`wget` via `os/exec`) rather than importing `net/http`, so the
gate stays strict. `archive/zip`, `encoding/json`, `os/exec`, `net` (plain) are all fine.

### 6.7 cgo build & `//export` discipline

- The Java `native` method list and the Go `//export` set must stay 1:1. After the port,
  verify by building the `.so` (needs NDK) and running
  `nm -D libdroidkit.so | grep Java_com_malivvan_droidkit`.
- `-buildmode=c-shared` with `//export` requires cgo — this is why §2.1 exists.
- `GOOS=android` defaults to `CGO_ENABLED=0` in most toolchains; the CLI's
  `droidkit/build.go` already sets `CGO_ENABLED=1` + NDK CC/CXX for the real build.

---

## 7. Risks / gotchas

1. **cgo vs. rule #1** — resolved by §2.1 (deliberate rewrite). Do not "creatively"
   try to avoid cgo for `//export`; it is impossible, and droidkit's Java host depends
   on those exact symbols.
2. **`gradlew` executable bit / `gradle-wrapper.jar`** — after moving the template into
   `droidkit/android/`, keep `gradlew` at `100755` (git records it) and re-`chmod +x`
   if a move strips it; `build.go` already re-chmods on generation.
3. **Embedded template path** — `droidkit/assets.go` must embed the directory that
   actually exists in its package dir (`//go:embed android`), and `build.go`'s
   `fs.WalkDir` root string stays `"android"`.
4. **Dependency build tags on Android** — `atotto/clipboard` is imported unconditionally
   in `app_core.go`. Verify it has an android-legal build path in Phase 0; if not, gate
   `App.Copy`/`App.Paste` behind `!android` and add android stubs (returning
   `ErrUnsupported`, or wire them to the JNI clipboard later). Same check for any
   transitive `godbus`/`x/sys` file pulled in without a build tag.
5. **`unix` build tag matches android** — §6.2 (`app_instance_unix.go`).
6. **Android `pumpUI` busy-loop** — §6.4 (block on a channel).
7. **`net/http` gate** — §6.6 (curl/wget).
8. **Commit hygiene** — never commit `build/android/`, `bin/`, `*.apk`, `*.so`,
   `example/example`, `.droidkit/`, `.idea/`.
9. **`go test ./...` excludes `example/`** (nested module) — test it separately
   (`cd example && go build ./...`).
10. **No real Android/NDK CI by default** — the desktop CI cannot run the NDK build; CI
    covers the `GOOS=android CGO_ENABLED=0` path only. The cgo path is verified on a
    machine with the NDK (documented command in §9).

---

## 8. Build-matrix / CI delta

- CI gains (cheap, host-only): `GOOS=android CGO_ENABLED=0 go build ./...`,
  `GOOS=android golangci-lint run ./...`, and `GOOS=android make check-imports`.
- `make cross` / `make cross-bsd` unchanged (desktop matrix).
- Optional follow-up: a dedicated `android` CI job with an NDK to build
  `libdroidkit.so` (needs `android-ndk` + `sdkmanager`; heavy — defer).

---

## 9. Definition of done

```bash
cd /home/malivvan/projects/appkit
gofmt -l .                                    # empty
go vet ./...                                  # + GOOS=darwin / GOOS=windows / GOOS=android
golangci-lint run ./...                       # 0 issues (host + darwin + windows + android no-cgo)
go test -race ./...                           # host (linux)
go test -run 'Script|Bridge' -count=1 .       # JS bridge behavior
make check-imports                            # no net/http or crypto/tls anywhere
make cross cross-bsd                          # desktop matrix
CGO_ENABLED=0 GOOS=android go build ./...     # android tooling path
go run ./cmd/droidkit version && go run ./cmd/droidkit doctor   # CLI smoke test
cd example && go build ./...                  # nested example module

# Real Android build (only on a machine with the NDK):
NDK="$HOME/Android/Sdk/ndk/29.0.14206865"
TC="$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin"
GOOS=android GOARCH=arm64 CGO_ENABLED=1 \
  CC="$TC/aarch64-linux-android24-clang" CXX="$TC/aarch64-linux-android24-clang++" \
  go build ./...
nm -D "$(find . -name libdroidkit.so | head -1)" | grep Java_com_malivvan_droidkit   # JNI symbols intact
```

Everything above must pass before the integration is merged.

---

## 10. Suggested commit sequence (one branch, atomic commits)

1. `docs: amend AGENTS.md for the Android cgo carve-out`
2. `appkit: add ErrUnsupported/ErrMultipleViews and Android permission catalog`
3. `appkit: add Android backend (JNI bridge, webview engine, Android.* features)`
4. `appkit: add droidkit build tool (config/build/toolchain + cmd/droidkit)`
5. `appkit: add Android example and merge CI/Makefile/README`
