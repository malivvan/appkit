# appkit [![Go Reference](https://pkg.go.dev/badge/github.com/malivvan/appkit.svg)](https://pkg.go.dev/github.com/malivvan/appkit) [![Release](https://img.shields.io/github/v/release/malivvan/appkit.svg?sort=semver)](https://github.com/malivvan/appkit/releases/latest) [![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**appkit** drives the web engine the operating system already ships (WKWebView,
WebView2, WebKitGTK, and the Android system WebView) behind one Go API, and layers
the platform services on top: windows, drag regions, native dialogs,
notifications, clipboard, tray, single-instance, URL/file opening, and
autostart - plus an Android backend with native device features and a
build/packaging tool that produces APKs and desktop release packages.

Platform libraries are loaded at runtime with [purego](https://github.com/malivvan/purego),
so any target cross-compiles from any host - no MinGW, no sysroots, `go install` just works.

The package is deliberately small and simple, with no hidden dependencies. The API is designed
to be declarative and goroutine-safe. No engine is bundled, so binaries stay small.

## Installation
```sh
# go 1.27.1+
go get github.com/malivvan/appkit@latest
```

## Supported Platforms

appkit binds the OS web engine through purego, so the following platforms are supported by simply setting
`GOOS` and `GOARCH` to the desired target and running `go build` or `go install`. The engine is chosen automatically
based on the OS.

| GOOS    | GOARCH                                                                           | Engine    |
|---------|----------------------------------------------------------------------------------|-----------|
| Linux   | amd64, arm64*, 386, armv7*, armv6*, armv5*, loong64*, ppc64le*, riscv64*, s390x* | WebKitGTK |
| FreeBSD | amd64, arm64*                                                                    | WebKitGTK |
| NetBSD  | amd64, arm64*                                                                    | WebKitGTK |
| Windows | amd64, arm64*, 386                                                               | WebView2  |
| Darwin  | amd64, arm64*                                                                    | WKWebView |
| Android | arm64, arm64* (via the Android build tool, JNI/cgo)                              | WebView   |

> Architectures marked with a `*` have only been tested to compile, not to run. If somebody has
> a machine of that architecture and can verify the runtime, please open an issue.

## Requirements
Either
[`webkit2gtk-4.1`](https://pkgs.org/search/?q=webkit2gtk-4.1&on=name)
([*stable*](https://webkitgtk.org/reference/webkit2gtk/stable/)) or
[`webkitgtk-6.0`](https://pkgs.org/search/?q=webkitgtk-6.0&on=name)
([*unstable*](https://webkitgtk.org/reference/webkitgtk/unstable))
is required at runtime. If both are installed the latest version will be used.
<table>
	<tr>
		<td style="font-size: 14px;font-weight: bold;">Debian / Ubuntu</td>
		<td><code>apt install libwebkit2gtk-4.1-0</code></td>
		<td><code>apt install libwebkitgtk-6.0-4</code></td>
	</tr>
	<tr>
		<td style="font-size: 14px;font-weight: bold;">RHEL / Fedora</td>
		<td><code>dnf install webkit2gtk4.1</code></td>
		<td><code>dnf install webkitgtk6.0</code></td>
	</tr>
	<tr>
		<td style="font-size: 14px;font-weight: bold;">Alpine</td>
		<td><code>apk add webkit2gtk-4.1</code></td>
		<td><code>apk add webkit2gtk-6.0</code></td>
	</tr>
	<tr>
		<td style="font-size: 14px;font-weight: bold;">Arch</td>
		<td><code>pacman -S webkit2gtk-4.1</code></td>
		<td><code>pacman -S webkitgtk-6.0</code></td>
	</tr>
	<tr>
		<td style="font-size: 14px;font-weight: bold;">Gentoo</td>
		<td colspan="2" align="center"><code style="margin:0px;padding:2px">emerge -av net-libs/webkit-gtk</code> (slot 4.1 or 6.0)</td>
	</tr>
	<tr>
		<td style="font-size: 14px;font-weight: bold;">NixOS</td>
		<td><code>nix-env -iA nixpkgs.webkitgtk_4_1</code></td>
		<td><code>nix-env -iA nixpkgs.webkitgtk_6_0</code></td>
	</tr>
	<tr>
		<td style="font-size: 14px;font-weight: bold;">FreeBSD</td>
		<td><code>pkg install webkit2-gtk3</code> (flavor 4.1)</td>
		<td><code>pkg install webkit2-gtk4</code></td>
	</tr>
	<tr>
		<td style="font-size: 14px;font-weight: bold;">NetBSD</td>
		<td><code>pkg_add webkit-gtk41</code></td>
		<td><em>not yet available (pkgsrc stuck at 2.36.8)</em></td>
	</tr>
</table>

> The environment variable `APPKIT_BACKEND` can be set to `webkit2gtk-4.1` or
> `webkitgtk-6.0` to force a specific WebKitGTK version.

## Quick start

```bash
mkdir hello && cd hello
go mod init hello
go get github.com/malivvan/appkit
```

```go
package main

import (
	"log"

	"github.com/malivvan/appkit"
)

func main() {
	app := &appkit.App{Name: "My App", Exit: true}

	view := &appkit.View{
		Width: 1280, Height: 800,
		URL: "app://index.html",
	}
	if err := app.Show(view); err != nil {
		log.Fatal(err)
	}
	defer view.Close()
	if err := app.Wait(); err != nil {
		log.Fatal(err)
	}
}
```

That is the whole program: a frameless, transparent 1280×800 window whose page is
the chrome. To serve real content, assign an `io/fs.FS` to `App.FS` and point the
view at an `app://` path (see [Core concepts](#core-concepts)). The goroutine
that shows the first window is pinned to its OS thread, so keep direct window
calls there; run code on the UI thread from elsewhere with
`view.Window(func(unsafe.Pointer) { … })`, or use the goroutine-safe `View`
methods (`Show`, `Hide`, `Maximize`, `Eval`, `Emit`, …).

To hide the console on Windows: `go build -ldflags="-H windowsgui" .`.

## Core concepts

**Declarative windows.** Define a `View` (geometry, options, bindings, first URL)
and hand it to `App.Show`. An `*App` is configuration plus a runtime scope, like
`http.Server` - settings are frozen on the first method call. `Wait` returns on
`App.Quit`, or when the last window closes if `App.Exit` is true.

**Secure Context** Assign an `io/fs.FS` to `App.FS` and every view is served from a
uniform **`app://`** origin - no ports and a secure context. COOP/COEP/CORP
isolation headers are attached wherever the backend can set response headers
(loopback, WebView2 and Android), and **SharedArrayBuffer** is available on
every backend, so `localStorage`, `crypto.subtle`, `getUserMedia` and
`SharedArrayBuffer` all work. HTML files are templates executed with the
requesting `View` as data (auto-escaped):

```html
<h1>{{.App.Name}}</h1>
<p>{{.URL}} - {{.Width}}x{{.Height}}</p>
```

**Bindings** `App.Bind` (app-wide) and `View.Bind` (per-view) are declarative
maps exposed on the page under `window.*`. The value's kind alone decides the
behavior - no struct walking or tags:

- Go function → callable; 0 args makes it an awaitable getter, 1 arg a setter
- `[2]any{getter, setter}` → readable+writable property
- Anything JSON-encodable → immutable constant

Names are dotted paths (`"api.call"` → `window.api.call`) validated at window
creation. `View.Bind` overrides `App.Bind`; all calls return Promises.

**Events** Every view gets a lightweight pub/sub bridge: `view.On` / `view.Off`
/ `view.Emit` on the Go side, `window.events` on the page (rename via
`App.Events`). Each event reaches every listener on both sides exactly once.

**Frameless by default** Windows are frameless and fully transparent unless
`View.Frame` is true (which asks for the ordinary OS-framed, opaque window) -
the page *is* the chrome. Mark movable regions with CSS (`-app-region: drag`;
Electron's `-webkit-app-region` alias is accepted), tracked live through
scrolling, resizing, and DOM changes. Double-clicking a drag region toggles
maximize. `State` controls resizability; `StateFixed` disables edge resizing.

## Security

`App.Security` is an opt-in hardening surface. Its zero value preserves the
original permissive behaviour (every `App.Bind` entry available to every view,
no CSP, no navigation policy); set `Strict: true` to enable the default-deny
model. Existing apps and tests are unaffected until they opt in.

```go
app := &appkit.App{Name: "My App", FS: assets}
app.Security = appkit.Security{
    Strict: true,
    CSP: "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
        "connect-src 'self'; object-src 'none'; base-uri 'self'",
    DevCSP: "",                       // replaces CSP while App.Debug is on
    AllowedOrigins: []string{"https://docs.example.com"},
    MinWebViewVersion: "120.0.0",
    Capabilities: []appkit.Capability{{
        Windows: []string{"main"},    // glob-match View.Label
        Permissions: []appkit.PermissionGrant{
            {Identifier: "app.echo"},
            {Identifier: "fs.read", Allow: []appkit.ScopeGlob{"$APPCONFIG/**"}},
            {Identifier: "events"},   // the events bridge itself
        },
    }},
}
view := &appkit.View{Label: "main", URL: "app://", Bind: bindings}
```

- **Capabilities are default-deny** (`Strict`). A view whose label matches no
  capability has no bindings and no events bridge; bindings the capability does
  not grant are never installed in that view. `Identifier` is a dotted binding
  name, `"*"` for all bindings, or `"events"` for the pub/sub bridge. Invalid
  capability config fails `App.Show`.
- **Navigation/origin policy.** In strict mode the native navigation handler
  (WebKitGTK `decide-policy`, WKWebView `WKNavigationDelegate`, WebView2
  `AddNavigationStarting`, Android `shouldOverrideUrlLoading`) allows only the
  view's own content origin in place. `AllowedOrigins` are cancelled in the view
  and opened in the system browser; any other origin (including `javascript:`
  and `data:` top-level navigations) is cancelled and revokes the view's bridge.
- **CSP.** When configured, the policy is sent as a `Content-Security-Policy`
  header on the loopback server (macOS / `App.HTTP`), the WebView2 scheme
  handler and the Android asset loader; WebKitGTK's `app://` scheme cannot carry
  response headers, so it is injected as a `<meta>` CSP at document start
  (enforcing every directive except `frame-ancestors`, `report-uri`, `sandbox`).
  appkit's own bridge/events scripts are native user scripts and are not
  affected by page CSP.
- **Argument scopes.** `RegisterScope("fs.read", []int{0}, nil)` declares which
  arguments of a binding are path-shaped or URL-shaped; strict views check them
  against the capability's `Allow`/`Deny` globs before the handler runs (Deny
  wins; an empty Allow with a non-empty Deny means "everything except Deny").
  Path globs support `$APPCONFIG`, `$APPLOCALDATA`, `$APPDATA`, `$APPCACHE`,
  `$HOME`, `$TMP`, `*` and `**`; URL globs are `scheme://host[:port]/path`.
  Scope checks validate the declared argument; handlers remain responsible for
  resolving symlinks and enforcing final filesystem policy.
- **Session token.** Strict views embed a random per-view token in the injected
  bridge init script (`window.__appkit_session__`); every bridge call carries
  it and stale/foreign contexts are rejected. Android additionally verifies the
  top-level document origin in Java and detaches/re-attaches the JS interface
  around navigation.
- **Engine version floor.** `MinWebViewVersion` is enforced on Windows (WebView2
  registry version) and Android (installed WebView package); Linux and macOS are
  OS-managed and skip the check.
- **Deliberately out of scope:** iframe-based payload isolation/encryption,
  automatic CSP nonce/hash generation for arbitrary bundles, and OS sandboxing.
  Same-origin subframes are treated as trusted app content.

## Desktop services

| Service         | API                                                                                                                                     |
|-----------------|-----------------------------------------------------------------------------------------------------------------------------------------|
| Systray         | `App.Tray` - declarative menu tree, checkboxes, submenus, per-item icons; Linux via D-Bus StatusNotifierItem, so no desktop is excluded ||
| Notifications   | `App.Notify`, `notify.Show`, `ShowOpts`, `Alert`, `Beep`                                                                                |
| Native dialogs  | `View.Dialog` - open / multi-open / save / directory with filters                                                                       |
| Clipboard       | `App.Copy` / `App.Paste`                                                                                                                |
| Single instance | `App.Exec` - later launches forward args and exit; `--new-instance` bypasses                                                            |
| Autostart       | `App.Autostart()` - XDG `.desktop`, `HKCU\…\Run`, or macOS LaunchAgent/`SMAppService`                                                   |
| Open / reveal   | `App.Open` / `App.Reveal`                                                                                                               |
| Runtime icon    | `App.Icon` (best-effort; Windows reads from executable resources)                                                                       |

Only one tray per process (`ErrAlreadyRunning` on a second).

## Window runtime state

`Show`, `Hide` (hide-to-tray: screen + taskbar), `Maximize`/`Minimize` and their
inverses, `Focus` (caret into the page), `Raise`, and `Maximized` (queries the OS
- correct after double-clicking a frameless drag area) are all goroutine-safe.

Geometry is deliberately **not mutable at runtime** - Wayland and GTK4 disagree
on client-side move/resize, so a unified setter would silently fail. Set the
initial size via `View.Width`/`Height`; for later changes, take the native handle
with `View.Window` and use the platform API.

### macOS notes

`View.FirstMouse` opts into first-click passthrough (clicks reach an unfocused
window). Opt in deliberately - the default protects destructive interfaces from
stray activation clicks. `Focus` recovers focus when your app knowingly took it
away; prefer it over `Raise`.

## Android

Android is a first-class backend: the same `App`/`View`/bindings/events API runs
over the Android system WebView (JNI bridge to a small Java host), and
`App.FS` is served in-process at `https://appkit.localhost/` via
`WebViewAssetLoader` (no localhost port). `app://` URLs work unchanged - they are
rewritten to that origin. One fullscreen view per process; window chrome, dialogs,
reveal and autostart return `ErrUnsupported`; `App.Backend()` is `"android"`.

```go
import "github.com/malivvan/appkit"

func main() {
	app := &appkit.App{
		Name: "My App",
		FS:   frontend, // served at https://appkit.localhost/
		Exit: true,
	}
	view := &appkit.View{URL: "app://app/index.html"}
	if err := app.Show(view); err != nil { log.Fatal(err) }
	if err := app.Wait(); err != nil { log.Fatal(err) }
}
```

On Android the build tool injects `appkit.RegisterAndroidMain(main)` via an
overlay, so `main()` is invoked by the Java host at startup.

### Native features

`appkit.Android` exposes Android capabilities (all no-ops off Android):
`Share`, `OpenURL`, `SetKeepAwake`, `SetTorch`, `SafeAreaJSON`, `SetBrightness`,
`BrightnessJSON`, `AppInfoJSON`, `SetOrientation`, `OrientationJSON`,
`SetStatusBar`, `BiometricAuthenticate`, `Notify`, `SecureSet`/`SecureGet`/
`SecureDelete`, `Haptic`, `GetLocation`, `SetMotion`, `SetProximity`, `Speak`,
`StopSpeak`, `StorageJSON`, `StoragePath`, `PowerJSON`, `NetworkJSON`,
`SetKeyboardWatch`, `SetScreenProtect`, `CapturePhoto`, `CaptureVideo`,
`StartForegroundService`, `StopForegroundService`, `AcquireWakeLock`,
`ReleaseWakeLock`, `RequestIgnoreBatteryOptimization`,
`IsIgnoringBatteryOptimizations`, `KeepAlive`, `PerformGlobalAction`,
`DispatchGesture`, `CheckPermission`, `RequestPermission`, `RequestPermissions`.

`appkit.OnAppEvent(t AppEventType, cb func(map[string]any)) func()` subscribes to
typed Android events (`EventActivityCreated`, `EventActivityStarted`,
`EventActivityResumed`, `EventActivityPaused`, `EventActivityStopped`,
`EventApplicationLowMemory`, `EventBatteryChanged`, `EventNetworkChanged`,
`EventThemeChanged`, `EventScreenLocked`, `EventScreenUnlocked`).

### Build tool

The build/packaging CLI lives at `./cmd` as its own Go module
(`github.com/malivvan/appkit/cmd`, with a `replace` to `..`), so its
dependencies (nFPM, winres, ...) never leak into the appkit library module. The
CLI module requires Go 1.27.4+ (its packaging dependencies do); the library
itself requires Go 1.27.1+. It reads `appkit.yml`, searching upward from the
current directory, or takes a global `--config` path. The repository's showcase app is `./demo`, which ships
its own `demo/appkit.yml` (responsive desktop + Android UI, Android native
bridge, and all packaging formats):

```sh
cd cmd
go build -o ../appkit .                 # or: go run . <command>
cd ..

./appkit --config demo/appkit.yml doctor --fix --yes   # ensure Android toolchain
./appkit --config demo/appkit.yml build                # -> demo/bin/appkit-demo.apk
./appkit --config demo/appkit.yml dev                  # build -> install -> launch -> logs -> watch
./appkit --config demo/appkit.yml pack --format all    # Android APK + Linux/Windows/macOS packages

./appkit init --scaffold                # new project: appkit.yml + main.go + frontend/
./appkit perm add camera location       # or --preset remote_control

make demo-apk                           # convenience wrapper for the demo build
make demo-pack                          # all release packages for the demo
```

Commands: `init`, `perm list|add|remove|preset`, `build`, `pack`, `run`, `dev`,
`device`, `logs`, `clean`, `doctor`, `version`. `appkit.yml` holds the app id,
name, version, SDK levels, ABIs, permission keys, Go build tags/ldflags, output
dir and the `package:` section. Permissions are data
(`appkit.AndroidPermissionCatalog` / `AndroidPermissionPresets`); the manifest
is generated at build time. Only enabled permission keys are declared: the
accessibility service, keep-alive foreground service and boot receiver (plus
library-injected permissions such as `USE_BIOMETRIC`) are omitted unless their
keys are enabled, so a default `appkit init` + `appkit build` APK does not
declare sensitive components that Google Play Protect blocks when sideloaded.
Signed releases read `APPKIT_KEYSTORE_FILE`,
`APPKIT_KEYSTORE_PASSWORD`, `APPKIT_KEY_ALIAS`, `APPKIT_KEY_PASSWORD`; without
them release falls back to the debug keystore. `doctor --fix --yes` installs the
SDK/NDK/JDK on CachyOS/Arch and Ubuntu/Debian; the appkit-managed SDK/NDK live in
`~/.appkit/sdk` and `~/.appkit/env` is written for your shell.

Everything appkit generates for Android lives in `~/.appkit` (override with
`APPKIT_HOME`):

```
~/.appkit/env                                  shell environment (ANDROID_HOME, NDK, PATH)
~/.appkit/sdk/                                 managed Android SDK + NDK
~/.appkit/projects/<project>-<hash>/           persistent Gradle/Java scaffold per project
~/.appkit/projects/<project>-<hash>/gradle-home/ per-project Gradle cache (GRADLE_USER_HOME)
```

A project repository only carries `appkit.yml`, its Go sources and web assets
(for example `frontend/` or `demo/assets/`) - never Java or Gradle files. The embedded Gradle/Java host template is
rendered into the project's scaffold under `~/.appkit/projects/`, and the
scaffold is re-synced with the current `appkit.yml` and embedded template before
every build/compile/assemble step, so config changes, template fixes and appkit
updates always reach the next build. The scaffold persists between builds for
incremental Gradle caches; only the APK is copied back into `build.output_dir`.
Gradle caching is enabled per project automatically: the Gradle wrapper,
dependency caches and the local build cache (`org.gradle.caching=true`) live in
the scaffold's `gradle-home/` directory, which appkit passes as
`GRADLE_USER_HOME` (an explicitly set `GRADLE_USER_HOME` in your environment is
still respected). `appkit clean` removes `bin/` (plus any legacy project-local
`build/android`) and Gradle intermediates while keeping the scaffold sources
and the per-project Gradle cache for fast rebuilds.

Every command has built-in help (`appkit <command> --help`), a global `--config`
flag, and shell completion via `appkit completion bash|zsh|fish|powershell`.

### Release packages (`pack`)

`appkit pack` compiles the desktop app and produces release packages for all
platforms. Formats are selected with `--format` (comma-separated):

| Format | Platform | Tool | Artifact |
|---|---|---|---|
| `android` (default) | Android APK | Gradle/NDK | `bin/<app>.apk` |
| `deb` | Debian/Ubuntu | nFPM | `.deb` |
| `rpm` | Fedora/RHEL | nFPM | `.rpm` |
| `apk` | Alpine | nFPM | `.apk` |
| `ipk` | opkg targets | nFPM | `.ipk` |
| `arch` / `archlinux` | Arch Linux | nFPM | `.pkg.tar.zst` |
| `msi` / `windows` | Windows installer | nFPM + winres | `.msi` |
| `darwin` / `macos` / `osx` | macOS universal | pure Go fat Mach-O + `.icns` | `_darwin_universal` + `.app` |

`--format linux` selects the five Linux formats; `--format all` selects Android
plus all Linux, Windows and macOS targets. When `--format` is omitted the
`package.formats` list from `appkit.yml` is used (and may include `android`),
falling back to `android`. The CI release workflow builds the demo's Android APK
and every configured package format on tagged releases and attaches them to the
GitHub release. Tagged releases also publish the cross-compiled CLI binaries
from `./cmd` as `appkit_<os>_<arch>` (with the release tag injected as the CLI
version) and the desktop demo binaries from `./demo` as
`appkit_demo_<os>_<arch>`.

Flags: `--backend gtk3|gtk4` (Linux runtime dependencies; default from config or
`gtk4`), `--arch amd64,arm64` (Linux/Windows; default `package.architectures` or
host `GOARCH`), `--output DIR` (default `build.output_dir`), `--depends` (extra
runtime dependencies appended), `--no-desktop` (skip `.desktop` entries, Windows
shortcuts and the macOS `.app` bundle). macOS always produces a universal
`amd64`+`arm64` executable regardless of `--arch`.

Linux runtime dependencies are selected per format and GTK backend (all the
other libs appkit loads - glib, gdk-pixbuf, libX11, gio - are transitive
dependencies of these):

| Format | gtk3 | gtk4 |
|---|---|---|
| deb | `libgtk-3-0t64 \| libgtk-3-0`, `libwebkit2gtk-4.1-0 \| libwebkit2gtk-4.0-37` | `libgtk-4-1`, `libwebkitgtk-6.0-4` |
| rpm | `gtk3`, `webkit2gtk4.1` | `gtk4`, `webkitgtk6.0` |
| apk (Alpine) | `gtk+3.0`, `webkit2gtk-4.1` | `gtk4.0`, `webkit2gtk-6.0` |
| arch | `gtk3`, `webkit2gtk-4.1` | `gtk4`, `webkitgtk-6.0` |
| ipk | *(none by default)* | *(none by default)* |

openSUSE uses different RPM names (`libgtk-3-0`, `libwebkit2gtk-4_1-0`,
`libgtk-4-1`, `libwebkitgtk-6_0-4`) and opkg targets vary: use `package.depends`
or `--depends` to add/override dependencies. The Windows MSI installs the
executable under `Program Files/<name>/`, embeds the icon, manifest and version
info into the `.exe`, and (unless `--no-desktop`) creates Start Menu and Desktop
shortcuts. The macOS output is a universal Mach-O executable plus a
`<Display Name>.app` bundle with `Info.plist` and an `.icns` icon.

```yaml
package:
  name: my-app
  maintainer: "Me <me@example.com>"
  description: "My app"
  homepage: "https://example.com"
  license: "MIT"
  binary: my-app
  backend: gtk4
  architectures: [amd64, arm64]
  formats: [deb, rpm, apk, ipk, arch, msi, darwin]
  depends: []          # extra deps appended for Linux packages
  icon: icon.png       # PNG icon; default appkit's built-in icon
  desktop: true        # .desktop / Windows shortcuts / macOS .app bundle
```

`package.icon` accepts a PNG and is applied on every target: Linux hicolor
theme icons (16-256 px) plus the `.desktop` `Icon=` entry, the Windows `.exe`
resource and MSI shortcut icon, the macOS `.icns` in the `.app` bundle, and the
Android launcher mipmaps (`ic_launcher.png` / `ic_launcher_round.png`, 48-192
px, generated at scaffold-sync time). When unset, appkit's built-in icon
(`app.png`) is used on every platform, Android included.

## Demos & testing

`./demo` is the single showcase app for every platform - desktop and Android -
and carries `demo/appkit.yml` for the Android target and packaging. The same
page is loaded on desktop (custom borderless chrome) and on Android (fullscreen,
responsive touch layout with safe-area insets and a Mobile section wired to
`appkit.Android.*`; desktop-only sections hide themselves).

```bash
go run ./demo             # desktop showcase window (custom chrome, all features)
go run ./demo -frame      # the same showcase with the OS window frame
go run ./demo -http       # UI over loopback http://localhost (App.HTTP)
go run ./demo -tray       # showcase + tray
go run ./demo -selftest   # automated desktop self test, exit 0/1

# Android showcase + packages (needs the appkit toolchain)
cd cmd && go build -o ../appkit . && cd ..
./appkit --config demo/appkit.yml doctor --fix --yes
./appkit --config demo/appkit.yml build        # -> demo/bin/appkit-demo.apk
./appkit --config demo/appkit.yml pack         # Android APK + desktop packages
```

```bash
go test ./...             # unit + GUI smoke tests (GUI tests self-skip headless)
go test -short ./...      # headless-only
xvfb-run -a go test ./... # Linux GUI tests under Xvfb
```

Standalone subpackage demos: `tray/demo`, `notify/demo`, `dialog/demo`.
`make all` runs build, vet, tests, the import check, the cross-build matrix,
the Android tooling build, the `cmd` tool module checks, and the JS-parsing check.

## Troubleshooting

- **"none of [libgtk-3.so.0 …] could be loaded"** - install a WebKitGTK package
  (see [Requirements](#requirements)) and confirm it is on the loader path:
  `ldconfig -p | grep -E 'gtk|webkit'`.
- **Black/blank window on Linux** - another GTK stack may be loaded, or you are
  missing the matching `libepoxy`/GPU driver; try `APPKIT_BACKEND` to pin a
  stack, or run under `xvfb-run` to isolate display issues.
- **No window on a headless box** - there is no display; use `xvfb-run -a`.
- **Notifications do nothing on macOS** - UserNotifications need a bundled
  `.app` the user has granted permission; `ErrUnavailable` is returned otherwise.
- **WebView2 missing on Windows** - install the Evergreen runtime (the app
  returns a clear error rather than crashing).


## License

See [`LICENSE`](LICENSE).
