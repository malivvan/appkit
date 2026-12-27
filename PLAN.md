# PLAN — Android backend + Android build tool for appkit

> Executor: an agent running under Reasonix.
> Goal: port the external Android toolkit (https://github.com/malivvan/droidkit —
> the name is retired on integration) in its entirety into `github.com/malivvan/appkit`,
> so appkit gains a native Android WebView backend (a fourth backend alongside
> darwin/linux+bsd/windows) plus an Android build tool. The Android API mirrors the
> existing appkit `App`/`View` API, and the number of new sub-packages is minimized.

**Naming rule:** the retired name must not appear anywhere in appkit — not in code,
identifiers, packages, the CLI, the config file, the Java host, JNI symbols, the
WebView origin, environment variables, docs, or comments.

---

## 0. What this produces

1. **Builds** for Android: `GOOS=android CGO_ENABLED=0 go build ./...` (tooling
   path) and, with an NDK, `GOOS=android GOARCH=arm64 CGO_ENABLED=1 go build ./...`
   (the real JNI path), without breaking any desktop target.
2. **Exports** `appkit.Android.*` native features + `appkit.OnAppEvent` alongside
   the unchanged desktop `App`/`View` API.
3. **Ships** an Android build CLI at **`./cmd`** (`cmd/main.go`, package `main`),
   backed by **one** new sub-package: `android/` (package `android`).
4. **Keeps** the desktop matrix (`make cross`, `make cross-bsd`, CI) green and the
   no-cgo / no-`net/http` / no-`crypto/tls` invariants intact everywhere except the
   one deliberate carve-out in §2.1.

---

## 1. Key decisions & contract changes

### 1.1 cgo carve-out (deliberate AGENTS.md rewrite)

The Android backend is a JNI bridge: `//export Java_com_malivvan_appkit_…` symbols
in a `-buildmode=c-shared` library. Go cannot export C-callable symbols without cgo,
and the Java host (`System.loadLibrary` + JNI `native` methods) needs them.
`AGENTS.md` hard rule #1 is amended: **no cgo except the Android JNI bridge**
(`//go:build android && cgo`); every desktop target stays purego / `CGO_ENABLED=0`.

### 1.2 Android is a fourth backend reusing appkit's bridge

- Reuse `App`, `View`, `State`, `bind_core.go`, `bind_bridge.go` (the
  `window.__webview__` + `onReply` protocol), `bind_events.go`, `app_content.go`
  (`fsContentFunc`) unchanged.
- Do **not** duplicate the source toolkit's `bind.go` JS bridge or its
  `App`/`View`/`State`/`appRuntime` — appkit already has supersets.
- Port only the genuinely Android-only code: JNI C bridge, `Android.*` native
  features, `OnAppEvent`, permission catalog.
- If it must be built into a host dev tool, use `cmd/` (package main).

### 1.3 Package layout (minimize sub-packages)

| New | Kind | Content |
|---|---|---|
| `app_permissions.go` | root file (no tag) | permission catalog + presets + manifest/feature XML (`AndroidPermission…` prefix). |
| `app_android.go` | root `//go:build android` | `Android` singleton + features + `OnAppEvent`; Android app services (`setAppIcon`, `openURL`, `revealFile`, autostart stub, single-instance transport stubs). |
| `lib_android.go` | root `//go:build android && cgo` | `webview` engine + JNI C bridge + `//export` + `RegisterAndroidMain`. |
| `lib_android_nocgo.go` | root `//go:build android && !cgo` | engine stubs for the no-cgo tooling path. |
| `android/` | **one** sub-package | merged config + build + toolchain + embedded template. |
| `android/template/` | embedded tree | Gradle/Java host (package `com.malivvan.appkit`), icons, wrapper. |
| `cmd/` | CLI (`cmd/main.go`) | merged CLI + terminal UI helper (`cmd/ui.go`). |
| `example/` | nested module | example app importing `github.com/malivvan/appkit`. |

### 1.4 Names (the retired name is gone everywhere)

| Thing | Value |
|---|---|
| Go module | `github.com/malivvan/appkit` |
| Build-tool sub-package | `github.com/malivvan/appkit/android` (dir `android/`) |
| CLI | `./cmd` (`cmd/main.go`); build with `go build -o appkit ./cmd` |
| Config file | `appkit.yml` |
| Java package / classes | `com.malivvan.appkit` (`AppkitBridge`, `AppkitJSBridge`, `AppkitPathHandler`, `AppkitAccessibilityService`, `AppkitBootReceiver`, `AppkitForegroundService`, `MainActivity`) |
| JNI symbols | `Java_com_malivvan_appkit_AppkitBridge_native*` |
| WebView origin | `https://appkit.localhost/` |
| Env vars | `APPKIT_KEYSTORE_FILE/PASSWORD`, `APPKIT_KEY_ALIAS/PASSWORD` |
| Tool env file | `~/.appkit/env` |
| Example module | `github.com/malivvan/appkit/example` |

---

## 2. Build-tag discovery (critical)

**`GOOS=android` also satisfies the `linux` build tag** (and the `unix` implicit
tag). Consequences handled:

- Desktop unix/linux files get `&& !android`: `lib_unix.go`, `app_unix.go`,
  `app_instance_unix.go` (`unix && !android`), `dialog/dialog_unix.go`,
  `notify/notify_unix.go`, `tray/tray_unix.go`, and their `_unix_test.go`.
- The `*_other.go` fallbacks were `!darwin && !windows && !linux && !freebsd && !netbsd`
  (excluded on android because android matches `linux`) → changed to
  `android || (!darwin && !windows && !linux && !freebsd && !netbsd)`.
- Desktop `demo/main.go`, `dialog|notify|tray/demo/main.go` tagged `//go:build !android`
  (Go forbids linking main packages for android with `CGO_ENABLED=0`).

---

## 3. API alignment (Android behavior)

Same Go types/signatures as desktop (parity is automatic); Android-specific behavior:

| API | Android |
|---|---|
| `App.Show` | first view creates engine; second → `ErrMultipleViews`. |
| `App.Wait` | blocks until `Quit` or Activity finish (`nativeShutdown` → `signalExit`). |
| `App.Quit` | `signalExit()` + tell Java to finish the Activity. |
| `App.Notify/Copy/Paste` | Notify → `Android.Notify`; Copy/Paste → clipboard or `ErrUnsupported`. |
| `App.Open` | `Android.OpenURL`. |
| `App.Reveal` | `ErrUnsupported`. |
| `App.Backend()` | `"android"`. |
| `App.FS` | served at `https://appkit.localhost/` via WebViewAssetLoader → JNI → `fsContentFunc`. |
| `App.HTTP`, `Tray`, `ID/Exec`, `Autostart` | ignored / `ErrUnsupported` / no-op. |
| `View.On/Off/Emit/Eval/Navigate` | exact appkit signatures; `Navigate` maps `app://` → `https://appkit.localhost/`. |
| `View.Window` | passes `nil`. `Close/Show/Hide/Focus/Raise/Maximize/Minimize/…` no-ops. `Maximized` false. `Dialog` `ErrUnsupported`. |
| `View.Ready` | once on first page finish. |
| `appkit.Android.*` | full feature set (`Share`, `OpenURL`, `SetKeepAwake`, `SetTorch`, `SafeAreaJSON`, `SetBrightness`, `BrightnessJSON`, `AppInfoJSON`, `SetOrientation`, `OrientationJSON`, `SetStatusBar`, `BiometricAuthenticate`, `Notify`, `SecureSet/Get/Delete`, `Haptic`, `GetLocation`, `SetMotion`, `SetProximity`, `Speak`, `StopSpeak`, `StorageJSON`, `StoragePath`, `PowerJSON`, `NetworkJSON`, `SetKeyboardWatch`, `SetScreenProtect`, `CapturePhoto`, `CaptureVideo`, `StartForegroundService`, `StopForegroundService`, `AcquireWakeLock`, `ReleaseWakeLock`, `RequestIgnoreBatteryOptimization`, `IsIgnoringBatteryOptimizations`, `KeepAlive`, `PerformGlobalAction`, `DispatchGesture`, `CheckPermission`, `RequestPermission`, `RequestPermissions`). |
| `appkit.OnAppEvent` | exact signature. |
| `appkit.ErrUnsupported`, `ErrMultipleViews` | new exported sentinels. |
| `AndroidPermission…` | catalog/presets/XML/normalize helpers. |

---

## 4. Implementation phases (progress)

- [x] **Phase 0** — spike: desktop unix files `&& !android`, `_other.go` include
  android, demos `!android`; host build green; dependency risk (purego/clipboard)
  cleared.
- [x] **Phase 1** — `AGENTS.md` cgo carve-out + Android notes; `ErrUnsupported`/
  `ErrMultipleViews`; `.gitignore`.
- [ ] **Phase 2** — `app_permissions.go` + tests.
- [x] **Phase 3** — Android backend (`lib_android.go`, `lib_android_nocgo.go`,
  `app_android.go`). Host + `GOOS=android CGO_ENABLED=0 go build`, and real
  `GOOS=android GOARCH=arm64 CGO_ENABLED=1` NDK cgo compile all pass.
- [x] **Phase 4** — `android/` build-tool package + `cmd/` CLI + tests (host tests green; `make check-imports` green; `go run ./cmd version` works).
- [x] **Phase 5** — Java template renames + JNI protocol tweak + `example/` (example module builds/vets).
- [x] **Phase 6** — Makefile (`cross-android`) / CI (android build + import gate) / build matrix.
- [x] **Phase 7** — README + final verification (all DoD checks pass).
- [ ] **Review** — full diff vs plan, fix gaps/bugs, final commit.

### Phase notes / detailed guidance

**Phase 2 (`app_permissions.go`)**: port the catalog verbatim, prefix all types/functions
`AndroidPermission…` (`Catalog`, `Lookup`, `DefaultKeys`, `Known`, `Normalize`, `Has`,
`Add`, `Remove`, `Presets`, `LookupPreset`, `ExpandPreset`, `Expand`, `UseXML`,
`UseFeaturesXML`). No build tag, no imports beyond stdlib.

**Phase 3**: 
- `lib_android.go` (`android && cgo`): JNI C preamble + helpers + Go→Java bridge
  funcs + `RegisterAndroidMain` + `//export Java_com_malivvan_appkit_AppkitBridge_native*`;
  `webview` struct carrying fields shared files need (`bindings`, `events`,
  `eventsGlobal`, `onReady`/`onReadyFired`, `serve`, `userScriptSrcs`, `calls`, `mu`);
  platform hooks (`ensureInit`, `platformBackend`, `newView`, `pumpUI` blocks on a wake
  channel, `wakeUI`, `setAppIcon`, `openURL`, `revealFile`); engine methods
  (`Bind/BindBatch/Unbind`, `Init/pushUserScript`, `Eval`, `Dispatch`, `Navigate`,
  `Window`→nil, no-op window ops, `Maximized`→false, `Dialog`→`ErrUnsupported`,
  `markReady`); `nativeServeAsset` via `invokeContentFunc(w.serve, ...)`;
  `nativeGetRuntimeScript` returns active view's concatenated scripts;
  `nativeHandleMessage` → `w.onMessage`; `w.resolve` → `window.__webview__.onReply`.
- `lib_android_nocgo.go` (`android && !cgo`): stubs + `RegisterAndroidMain`.
- `app_android.go` (`android`): `Android.*`, `OnAppEvent`, `emitAppEvent`/`emitEventToJS`,
  `AppEventType` constants, `permissionManifestName` → `AndroidPermissionLookup`,
  `setAppIcon`/`openURL`/`revealFile`/autostart/single-instance stubs.

**Phase 4**: `android/config.go`, `android/build.go` (embed walk root `"template"`),
`android/toolchain.go` (no `net/http` — curl/wget via `os/exec`; no UI),
`android/assets.go` (`//go:embed template`), `android/template/**`;
`cmd/main.go` (CLI), `cmd/ui.go` (ANSI helpers); tests ported. `go run ./cmd version`.

**Phase 5**: rename Java files/classes/package, JNI export names, `main_android.go.tmpl`
→ import `github.com/malivvan/appkit` + `appkit.RegisterAndroidMain(main)`; add one
`@JavascriptInterface postMessage(String)` routing to `nativeHandleMessage`; example
module + `appkit.yml`.

**Phase 6**: Makefile `cross-android` target; CI android no-cgo step; keep
`check-imports` green (no `net/http`/`crypto/tls`).

**Phase 7**: README Android + build-tool sections; run §5 DoD.

---

## 5. Definition of done

```bash
gofmt -l .                                    # empty
go vet ./...                                  # + GOOS=darwin / GOOS=windows / GOOS=android
golangci-lint run ./...                       # 0 issues (host + darwin + windows + android no-cgo)
go test -race ./...                           # host (linux)
go test -run 'Script|Bridge' -count=1 .
make check-imports
make cross cross-bsd
CGO_ENABLED=0 GOOS=android go build ./...
go run ./cmd version && go run ./cmd doctor
cd example && go build ./...

# Real Android build (needs NDK):
NDK="$HOME/Android/Sdk/ndk/29.0.14206865"
TC="$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin"
GOOS=android GOARCH=arm64 CGO_ENABLED=1 \
  CC="$TC/aarch64-linux-android24-clang" CXX="$TC/aarch64-linux-android24-clang++" \
  go build ./...
nm -D "$(find . -name libappkit.so -o -name '*.so' | head -1)" | grep Java_com_malivvan_appkit
```
