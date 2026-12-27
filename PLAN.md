# PLAN — Android backend + Android build tool for appkit

> Executor: an agent running under Reasonix.
> Goal: port the external Android toolkit in its entirety into
> `github.com/malivvan/appkit`,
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
- [x] **Phase 2** — `app_permissions.go` + tests.
- [x] **Phase 3** — Android backend (`lib_android.go`, `lib_android_nocgo.go`,
  `app_android.go`). Host + `GOOS=android CGO_ENABLED=0 go build`, and real
  `GOOS=android GOARCH=arm64 CGO_ENABLED=1` NDK cgo compile all pass.
- [x] **Phase 4** — `android/` build-tool package + `cmd/` CLI + tests (host tests green; `make check-imports` green; `go run ./cmd version` works).
- [x] **Phase 5** — Java template renames + JNI protocol tweak + `example/` (example module builds/vets).
- [x] **Phase 6** — Makefile (`cross-android`) / CI (android build + import gate) / build matrix.
- [x] **Phase 7** — README + final verification (all DoD checks pass).
- [x] **Review** — full diff vs plan, fix gaps/bugs, final commit.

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

---

## 6. Linux packaging via nFPM (deb / rpm / apk / ipk / Arch)

Extend `appkit pack` (the `./cmd` tool) so it can also compile the desktop
(Linux) app and produce release packages with `github.com/goreleaser/nfpm/v2`
(targets `deb`, `rpm`, `apk`, `ipk`, `archlinux`) for either the **GTK3** or
**GTK4** appkit backend. nFPM is imported only by `cmd/` (package main), never
by the appkit library or the `android/` package.

### 6.1 Runtime dependency research

What appkit actually loads on Linux (`lib_unix.go` / `dialog` / icons, all via
purego `dlopen`):

- always: `libglib-2.0.so.0`, `libgobject-2.0.so.0`
- **GTK3 backend:** `libgtk-3.so.0`, `libwebkit2gtk-4.1.so.0` (fallback
  `libwebkit2gtk-4.0.so.37`), `libjavascriptcoregtk-4.1.so.0` (fallback 4.0)
- **GTK4 backend:** `libwebkitgtk-6.0.so.4`, `libgtk-4.so.1`,
  `libjavascriptcoregtk-6.0.so.1`
- optional: `libX11.so.6` / `libgdk_pixbuf-2.0.so.0` (window icons),
  `libgio-2.0.so.0` (GTK4 file dialog)

Every one of these is a transitive dependency of the distro's GTK + WebKitGTK
packages, so the package only needs to depend on GTK + WebKitGTK for the chosen
backend (verified against Debian/Ubuntu, Fedora, Alpine, Arch packaging data):

| Format | Backend | `Depends` |
|---|---|---|
| `deb` | gtk3 | `libgtk-3-0t64 \| libgtk-3-0`, `libwebkit2gtk-4.1-0 \| libwebkit2gtk-4.0-37` |
| `deb` | gtk4 | `libgtk-4-1`, `libwebkitgtk-6.0-4` |
| `rpm` | gtk3 | `gtk3`, `webkit2gtk4.1` (Fedora/RHEL names) |
| `rpm` | gtk4 | `gtk4`, `webkitgtk6.0` |
| `apk` | gtk3 | `gtk+3.0`, `webkit2gtk-4.1` |
| `apk` | gtk4 | `gtk4.0`, `webkit2gtk-6.0` |
| `ipk` | gtk3/gtk4 | *(none by default — opkg targets vary; override via `depends`)* |
| `arch` | gtk3 | `gtk3`, `webkit2gtk-4.1` |
| `arch` | gtk4 | `gtk4`, `webkitgtk-6.0` |

Notes from the research:
- Debian/Ubuntu: the `t64` time64 rename makes GTK3 `libgtk-3-0t64` on Debian
  trixie / Ubuntu 24.04+ and `libgtk-3-0` on older releases — use dpkg
  alternatives (`|`). Debian `Depends` is rendered verbatim, so alternatives
  work; WebKit 4.1 (`libwebkit2gtk-4.1-0`) and legacy 4.0
  (`libwebkit2gtk-4.0-37`) are both covered the same way. GTK4 is
  `libwebkitgtk-6.0-4` + `libgtk-4-1`.
- Fedora/RHEL: `webkit2gtk4.1` provides `libwebkit2gtk-4.1.so.0` (GTK3) and
  `webkitgtk6.0` provides `libwebkitgtk-6.0.so.4` (GTK4); `gtk3`/`gtk4`.
  openSUSE uses different names (`libgtk-3-0`, `libwebkit2gtk-4_1-0`,
  `libgtk-4-1`, `libwebkitgtk-6_0-4`) — pass `--depends`/config overrides.
- Alpine: GTK packages are `gtk+3.0` / `gtk4.0`; the WebKit packages are
  `webkit2gtk-4.1` (GTK3) and `webkit2gtk-6.0` (GTK4 — note the name, it
  provides `libwebkitgtk-6.0.so.4`).
- Arch: `gtk3` + `webkit2gtk-4.1`, `gtk4` + `webkitgtk-6.0` (all in `extra`).
- ipk/opkg: OpenWrt does not ship WebKitGTK/GTK, and Yocto/OpenEmbedded names
  vary by layer — default to no declared dependencies and let the user add
  them with `depends:` in `appkit.yml` or `--depends`.

### 6.2 Design

- **Config (`appkit.yml`, `package:` section, parsed in `android/config.go`):**
  `name`, `maintainer`, `description`, `homepage`, `license`, `binary` (installed
  exe name), `backend` (`gtk3`|`gtk4`, default `gtk4`), `formats`,
  `architectures`, `depends` (extra deps appended), `desktop` (default `true`).
- **CLI (`appkit pack`, implemented in `cmd/`):**
  - `--format <list>` — `android`, `deb`, `rpm`, `apk`, `ipk`, `arch`/`archlinux`,
    `linux` (all five), `all` (android + all five). Default: config
    `package.formats` if set, else `android` (backwards compatible).
  - `--backend gtk3|gtk4`, `--arch <list>` (default `package.architectures` or
    host `GOARCH`), `--output <dir>` (default `build.output_dir`), `--depends
    <list>` (extra deps), `--no-desktop`. Existing Android flags (`--abi`,
    `--fat`, `--config`, `--generate-only`, `--compile-only`) stay.
  - Linux flow: compile the desktop binary per arch (`GOOS=linux GOARCH=<arch>
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w"` in `go.dir`), stage the
    binary (`/usr/bin/<binary>`, `0755`) and a generated `.desktop` entry
    (`/usr/share/applications/<name>.desktop`), then for each format × arch
    build an `nfpm.Info` (Depends from the table + extras, Contents) and write
    `pkg.Package(nfpm.WithDefaults(info), file)` into the output dir using
    `pkg.ConventionalFileName(info)`.
  - nFPM format names: `deb`, `rpm`, `apk`, `ipk`, `archlinux` (blank-import
    `nfpm/v2/{deb,rpm,apk,ipk,arch}` to register).
  - `cmd` keeps `//go:build !android` on every file so Android builds are
    unaffected.
- **Repo config**: root `appkit.yml` gains a `package:` section for the example.

### 6.3 Progress

- [x] Research dependency names per format/backend (Debian/Ubuntu, Fedora,
      Alpine, Arch, opkg).
- [x] `android/config.go`: `PackageConfig` parse/marshal/validate + tests.
- [x] `cmd/` packaging with nFPM and the dependency table (`cmd/pack_nfpm.go`).
- [x] Update root `appkit.yml` (`package:`), README, AGENTS.md.
- [x] Tests: dependency table, config round-trip, end-to-end packaging of a
      fixture app into all five formats (magic-byte/filename checks).
- [x] Verify: gofmt, vet, lint, tests, check-imports, cross/cross-bsd,
      cross-android, real `pack` runs for Linux/Windows/macOS.


---

## 7. Windows installers, macOS universal executables, and icons

### 7.1 Research / design

- **Windows installer (`msi`)** — nFPM's `msi` packager (registered by
  `nfpm/v2/msi`, pure Go via `go.digitalxero.dev/go-msi`, builds on Linux). Use
  `nfpm.MSI{ProductName, Manufacturer, InstallDir, Shortcuts}`: content
  destination `/Program Files/<installDir>/<binary>.exe` routes through
  INSTALLFOLDER (`Program Files/<installDir>`); Start Menu (`ProgramMenuFolder`)
  and Desktop (`DesktopFolder`) shortcuts target that destination. Shortcut
  `Icon` must be a PE file containing RT_ICON/RT_GROUP_ICON resources (raw .ico
  is rejected by nFPM), so the exe is patched with `github.com/tc-hib/winres`
  (`WriteToEXE`) after `GOOS=windows CGO_ENABLED=0 go build -H windowsgui` to
  add the application icon (from the PNG), a VERSIONINFO (name/description/
  company/version) and an application manifest (PerMonitorV2 DPI, Common
  Controls v6). MSI arch mapping: amd64→x64, arm64→arm64, 386→x86; unsupported
  architectures are filtered and a clear error is returned when none remain.
- **macOS universal (`darwin`)** — build darwin/amd64 and darwin/arm64
  (`CGO_ENABLED=0`), then combine with a pure-Go Mach-O fat writer (magic
  `0xcafebabe`, big-endian `fat_arch` entries, 4 KiB alignment, CPU/subtype read
  via `debug/macho`) — a `lipo -create` equivalent that works on any host.
  Output `<name>_<version>_darwin_universal` plus (unless `--no-desktop`) a
  `<Display Name>.app` bundle (`Contents/MacOS/<binary>` universal copy,
  `Contents/Info.plist` with CFBundleIdentifier from `app_id`, executable name,
  versions, CFBundleIconFile, NSPrincipalClass=NSApplication, and
  `Contents/Resources/<binary>.icns`). `.icns` is written in pure Go: container
  magic `icns` + chunks (`icp4`..`icp6`, `ic07`..`ic14`) holding PNG payloads
  scaled by `appkit.ScaleIconPNG`.
- **Icons on all platforms** — `package.icon` (PNG) defaults to appkit's
  embedded `app.png` via new `appkit.EmbeddedIcon`/`appkit.ScaleIconPNG`
  helpers:
  - Linux: hicolor theme PNGs 16,32,48,64,128,256 + `.desktop` `Icon=<name>`
  - Windows: exe icon resource (winres) + MSI shortcut icon
  - macOS: `.icns` in the `.app` bundle
  - Android: `res/mipmap-*/ic_launcher*.png` (48,72,96,144,192) replaced at
    generate time when `package.icon` is set.
- **`cmd/` as its own Go module** — `cmd/go.mod` (`module
  github.com/malivvan/appkit/cmd`, `replace github.com/malivvan/appkit => ..`)
  keeps nFPM/winres out of the library module. The CLI searches upward for
  `appkit.yml` and resolves all build/output paths from the config's directory.
- CLI tokens: add `msi`/`windows` and `darwin`/`macos`/`osx`; `linux` = five
  Linux formats; `all` = android + five Linux + msi + darwin.

### 7.2 Progress

- [x] `appkit.EmbeddedIcon` / `appkit.ScaleIconPNG` exports.
- [x] `PackageConfig.Icon` + format aliases (`msi`, `darwin`) in android/config.go.
- [x] Linux hicolor icons + `.desktop` Icon=; Windows MSI + winres exe resources;
      macOS universal Mach-O + `.icns` + `.app` bundle.
- [x] Android launcher mipmaps from `package.icon`.
- [x] `cmd/` extracted to its own module (`cmd/go.mod` + `cmd/go.sum`).
- [x] Tests: MSI packaging, winres patching, universal Mach-O parsing,
      ICNS encoding, icon loading/fallback, Android mipmap override.
- [x] Docs: README packaging + icons, AGENTS.md module/architecture, PLAN.md.
