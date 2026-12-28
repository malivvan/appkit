# AGENTS.md

Guidance for anyone - human or AI agent - modifying this repository. This file is
the contract: follow it unless a change explicitly and deliberately rewrites it.

## Hard rules

1. **No cgo - except the Android JNI bridge.** All *desktop* platform interaction
   goes through `purego` (runtime `dlopen` / `LoadLibrary`) or existing bindings;
   every desktop GOOS/GOARCH must cross-build from any host with `CGO_ENABLED=0`.
   The single exception is the Android backend (`//go:build android && cgo`),
   because JNI `//export` symbols have no purego equivalent; it is compiled only by
   the Android build tool, never on the host.
2. **Root `*.go` files are prefixed `app_`, `lib_`, `bind_`, or `view_`.** No
   exceptions: a new root file must pick a prefix, and the package doc lives on
   `app_core.go`. Subpackages (`dialog/`, `notify/`, `systray/`, `demo/`) are not
   subject to this.
3. **Verify the build matrix before submitting.** At minimum `GOOS=windows
   GOARCH=amd64`, `GOOS=darwin GOARCH=amd64`, `GOOS=linux GOARCH=arm64`, plus the
   BSD targets (`make cross`, `make cross-bsd`), the Android tooling path
   (`make cross-android`) and the `cmd` tool module (`make cmd-build`) must all
   build from the host. The real Android JNI build needs the NDK
   (`cd cmd && go run . build`).
4. **Preserve the declarative contract.** `View` = config + post-spawn handle;
   `App` = config + runtime scope with settings frozen (snapshotted) on the first
   method call. No nested settings structs, no post-hoc mutation of `App`/`View`.
5. **Geometry is immutable after `Show`.** Wayland and GTK4 disagree on
   client-side move/resize; a unified setter would silently fail. Escape hatch:
   the native handle via `View.Window`.
6. **Bindings are kind-dispatched, never type-reflected.** The value's kind alone
   decides the binding (function / `[2]any{getter, setter}` / constant). Never
   walk structs or maps, expand methods, or add `bind:"…"` tags.
7. **Validate binding names at window creation** - bad names fail `App.Show`
   loudly: no empty or whitespace segments, no collisions with `window.*`
   built-ins, appkit internals (`__webview__`, `__appkit*`) or the events global;
   a leaf and its namespace cannot both be bound.
8. **Keep the uniform `app://` origin and its isolation headers** (COOP/COEP/CORP)
   intact on every backend. SharedArrayBuffer availability depends on it.
9. **Serve `App.FS` bytes verbatim; pass data through bindings.** Pages are not
   rendered or templated server-side. Expose dynamic data - including app/view
   metadata - with a custom binding function in `App.Bind`/`View.Bind` and let
   the page render/escape it (for example through DOM `textContent`).
10. **Windows are frameless by default** (`View.Frame` opts into the OS frame and
    an opaque background) with full transparency; drag regions are CSS
    (`-app-region`) tracked at runtime, not native chrome.
11. **Respect per-platform threading.** The goroutine creating the first window is
    pinned to its OS thread; UI calls belong there. Background work re-enters via
    `View.Window(func(unsafe.Pointer))`, or uses the goroutine-safe `View` methods.
    There is no exported `Dispatch` - only the internal engine has one.
12. **Never bundle or extract a native library.** Features that cannot be cleanly
    supported return `ErrUnsupported` - no flaky shims, no downloaded engines.
13. **Run `go test ./...` and `go test -short ./...` before submitting.** GUI tests
    must self-skip (stay green) when the platform view cannot run, and be
    skippable via `-short`.

## Architecture

- `app_core.go` - `App` config + lazily-created runtime scope, `Wait`/`Quit`,
  `Notify`/`Copy`/`Paste`/`Backend`/`Open`/`Reveal`, view registry, URL-scheme
  allow-list. The engine initializes lazily on the first `Show` and icon/tray
  preparation runs asynchronously. The `appkit` package doc lives here.
- `app_autostart.go` - `Autostart` API and its shared label/slug/atomic-write
  helpers.
- `app_instance.go` + `app_instance_unix.go` - single-instance mode: the
  platform-independent claim/lock logic, and the Unix (`flock` + socket)
  transport (shared by Linux, BSD and macOS).
- `app_loopback.go` - the minimal loopback HTTP server used where `app://` is not
  available (macOS, or `App.HTTP`).
- `app_content.go` - `App.FS` resolver (`app://` paths, MIME map) and the
  request/response types.
- `app_icon.go` - app icon → tray/desktop icon helpers; exports `EmbeddedIcon`
  and `ScaleIconPNG`, reused by packaging and the Android launcher icon override.
- `app_{darwin,unix,windows}.go` - per-platform app services: icon install,
  open/reveal, single-instance transport (Windows), autostart backend.
- `app_security.go` - the opt-in security model: `App.Security` (CSP,
  default-deny capabilities, allowed origins, engine version floor), per-view
  policy resolution, navigation decisions and bridge revocation.
- `bind_core.go` - binding model, reflection wrapper, batch planning, declared
  argument scopes (`RegisterScope`) with path/URL capability glob matching,
  serial call queue, `webview.Bind`.
- `bind_bridge.go` - the generated JS bridge (init/bind/unbind scripts, raw-JSON
  reply embedding, per-view reply coalescing loop). `//go:build !js`.
- `bind_events.go` - the page-side pub/sub bridge and `View.On`/`Off`/`Emit`.
- `view_core.go` - `View`/window API: declarative `View`, `App.Show`, `State`,
  `View.Dialog`, the CSS drag-region tracker, and the shared `webview` handle
  methods.
- `lib_darwin.go` / `lib_unix.go` / `lib_windows.go` / `lib_android.go` - the
  per-platform engine: every direct platform-API call (WKWebView via objc,
  WebKitGTK via GTK including pinned zero-copy scheme responses and the
  document-viewer cache model / memory-pressure settings, WebView2 + Win32/COM
  including the architecture-specific `putBounds` FFI shim, Android system
  WebView via JNI). `lib_unix_pin.go` owns the pinned scheme buffer registry;
  `app_unix.go` owns the NVIDIA GPU env profile.
  **No engine-independent code belongs here.**
- `lib_android.go` (`android && cgo`) / `lib_android_nocgo.go` (`android && !cgo`) -
  the Android engine and its no-cgo tooling stubs (JNI bridge, `webview` over the
  Android system WebView, `https://appkit.localhost/` content origin).
- `app_android.go` (`android`) - Android app services: the `Android.*` native
  feature surface, `OnAppEvent`, per-platform service stubs, and the
  `NativeTool`/`Tools()` capability catalog an external automation or MCP
  gateway can expose. appkit ships no MCP server or gateway of its own.
- `app_permissions.go` - Android permission catalog, presets and manifest XML
  generators (shared by the runtime and the build tool). Exposes the
  `Permissions` key-list type (`Catalog`, `Lookup`, `Defaults`, `Known`,
  `Normalize`, `Expand`, `UseXML`, `UseFeaturesXML`, `Has`, `Add`, `Remove`,
  `Presets`, `LookupPreset`, `ExpandPreset`) and the `Permission`,
  `PermissionEntry`, `PermissionPreset` and `PermissionProtection` types with
  `PermissionNormal`/`PermissionDangerous`/`PermissionSignature`/
  `PermissionSpecial` constants.
- `android/` - the build-tool core: `appkit.yml` config (including the `package:`
  section), `~/.appkit` home layout (`home.go`: managed SDK, per-project
  scaffold dirs), Gradle scaffold generation/sync, NDK compile, Gradle assemble,
  toolchain doctor/install, and the embedded Gradle/Java template
  (`android/template/`, package `com.malivvan.appkit`).
- `cmd/` - the build/packaging CLI, its **own Go module** (`cmd/go.mod`,
  `replace` to `..`), built on Cobra (`github.com/spf13/cobra`): `cmd/main.go`
  (root command + shared helpers), `cmd_init.go`, `cmd_perm.go`, `cmd_build.go`
  (build/run), `cmd_dev.go` (dev/device/logs/clean), `cmd_doctor.go`, `cmd/ui.go`,
  and the packers (`pack_nfpm.go` for Linux deb/rpm/apk/ipk/arch via nFPM,
  `pack_msi.go` for Windows MSI via nFPM+winres, `pack_macos.go` for the macOS
  universal Mach-O + `.app` bundle).
- `demo/` - the showcase app for desktop and Android, with its own `appkit.yml`
  (Android target + packaging config, responsive mobile layout, Android native
  bridge section). `--selftest` drives a real desktop view (headless via
  `xvfb-run -a`); on Android desktop-only sections hide themselves and the UI
  adapts to touch/safe areas.
- `systray/`, `shortcut/`, `notify/`, `dialog/` - companion packages. `systray/`
  owns the purego desktop shell surfaces: tray icons and their menus (macOS
  `NSStatusItem`, Windows `Shell_NotifyIcon`, Linux/BSD D-Bus
  `StatusNotifierItem` + `com.canonical.dbusmenu`), native application menu bars
  (macOS `SetMenu`/`AttachMenu`, Windows per-window `AttachMenu`) and pop-up
  context menus (`ShowContextMenu`/`ShowContextMenuAt` on macOS/Windows). One
  shared `Item` model covers all three; Linux/BSD/Android return
  `ErrUnsupported` for application menu bars and standalone context menus (their
  tray menu is native via the `StatusNotifierItem` host). `shortcut/` registers
  system-wide hotkeys (macOS Carbon `RegisterEventHotKey`, Windows
  `RegisterHotKey` + a `WM_HOTKEY` pump, Linux X11 `XGrabKey`; Wayland and the
  BSDs return `ErrUnsupported`). `systray/`, `notify/` and `dialog/` ship `demo/`
  examples.
- `update/` - separate module (`update/go.mod`) implementing the ed25519-signed
  GitHub Releases auto-updater and atomic binary replace/rollback.
- `fcm/` - separate module (`fcm/go.mod`) wrapping the FCM HTTP v1 sender API.
- `README.md` - the user guide (concepts, API, CLI, platform notes) including the
  manual startup/memory measurement procedures and recorded IPC benchmark
  baseline.

## Design decisions & boundaries

- **Companion packages exist on purpose.** The core stays window + view only. New
  desktop services belong in a subpackage, not the core.
- **Error philosophy.** A feature a platform cannot cleanly support returns
  `ErrUnsupported` (or `ErrUnavailable`) - it never installs a shim that might
  half-work. Genuine failures (`App.Show`, `View.Dialog`, `App.Open`) return a
  wrapped error with an `appkit:` prefix.
- **`app://` first, loopback only when forced.** `app://` is a secure, isolated
  origin on every backend that supports it; the loopback server exists solely
  because macOS WKWebView cannot make a custom scheme a secure context.
- **No runtime geometry mutation** (see rule 5). This is a deliberate boundary,
  not a gap to fill.
- **One tray per process**; a second `Set`/`Run` returns `ErrAlreadyRunning`.
  Native menus and context menus live in the same `systray` package
  (`SetMenu`/`AttachMenu`/`RemoveMenu`, `ShowContextMenu`/`ShowContextMenuAt`);
  platforms without a clean native menu surface return `ErrUnsupported` instead
  of falling back to shims.
- **No bundled MCP gateway.** appkit exposes `appkit.Android.Tools()` (the
  `NativeTool` catalog) so an external process can build an MCP gateway, but no
  MCP server, client or gateway lives in this module.
- **The CLI is a separate module.** `cmd/` has its own `go.mod`
  (`github.com/malivvan/appkit/cmd`, `replace` to `..`), so the packaging
  dependencies (nFPM, winres) never leak into the appkit library module; nothing
  in the library imports `cmd/`.
- **HTTP-bearing helpers are separate modules.** `fcm/` (FCM HTTP v1 sender) and
  `update/` (GitHub Releases transport) each have their own `go.mod`, keeping
  `net/http`/`crypto/tls` out of the appkit library module (`make check-imports`
  enforces the restriction on the library and `cmd` modules).
- **Android scaffolding and toolchain live in `~/.appkit`.** Projects carry only
  `appkit.yml`, Go sources and web assets (for example `demo/assets/`) - never
  Java or Gradle files. The
  embedded template is rendered into `~/.appkit/projects/<project>-<hash>/`
  (override the root with `APPKIT_HOME`), keyed by the canonical project path,
  and kept there persistently for incremental builds. Every build step
  (generate/compile/assemble) re-syncs the scaffold from the current config and
  embedded template first, so settings and template changes are always applied.
  The managed SDK/NDK live in `~/.appkit/sdk` with shell env in `~/.appkit/env`.
  Gradle caching is per project too: `gradle-home/` inside the scaffold is
  passed as `GRADLE_USER_HOME` (unless the user already set it) and the template
  enables `org.gradle.caching=true`, so the wrapper distribution, dependency
  cache and build cache persist with the scaffold across clean/build cycles.
  `demo/` is the single showcase target (desktop + Android + packaging); the CLI
  points at `--config demo/appkit.yml`, and CI builds its Android APK and all
  configured packages for tagged releases.
- **Generated page scripts are statement-safe.** Every generated script is
  semicolon-terminated and scripts combined into one payload (the Android
  document-start runtime script) go through `joinScripts`. JavaScript's ASI
  does not insert a semicolon before a leading `(`, so concatenating IIFEs with
  a bare newline parses the next script as a call on the first one's result and
  aborts before bindings are installed.
- **Manifest components are permission-gated.** The Android template always
  renders the launcher mipmaps from appkit's built-in icon (or `package.icon`);
  no branded default icons live in `android/template/`. Sensitive manifest
  pieces - the accessibility service, keep-alive foreground service, boot
  receiver, and permissions contributed by library manifests (e.g.
  `USE_BIOMETRIC` from androidx.biometric) - are only declared when their
  `appkit.yml` permission key is enabled, so default builds do not trigger
  Google Play Protect's "App blocked to protect your device" sideload block.
- **The binding surface is the API.** Do not add reflection-driven convenience
  (struct walking, method expansion, tags) - the kind-dispatch rule is the whole
  contract and keeps the JS bridge small and predictable.
- **Security is opt-in and layered.** `App.Security` zero value keeps the
  original permissive behaviour; `Strict` enables default-deny per-view
  capabilities, the native navigation/origin policy, declared argument scopes
  and the per-view bridge session token. CSP is separate and enabled by setting
  `Security.CSP`. Argument scopes are declared via `RegisterScope`, never
  inferred by reflection.
- **Performance guardrails.** Keep the engine load out of `App.begin` (it runs
  on the first `Show`); keep icon/tray work off the startup path; keep replies
  as raw JSON expressions coalesced per view (no JSON-array-of-numbers for
  binary, no double encode); never set blanket CPU-compositing workarounds
  (`WEBKIT_DISABLE_DMABUF_RENDERER` / `WEBKIT_DISABLE_COMPOSITING_MODE`) - only
  the narrow NVIDIA flag; keep WebKitGTK's document-viewer cache model and
  memory-pressure limit; keep Android hardware acceleration, render priority
  and `onRenderProcessGone`. Run `make bench` when touching the bridge.

## Platform backends

- **Linux/BSD:** the WebKitGTK stack is chosen at runtime by whether
  `libwebkitgtk-6.0.so.4` loads (→ GTK4; else GTK3). **Never load both** - that
  corrupts GTK's type system and crashes `gtk_init`. `APPKIT_BACKEND` pins
  `webkitgtk-6.0` or `webkit2gtk-4.1`; an unloadable pin → warning + autodetect.
  GTK4 additionally loads `libgio-2.0.so.0` for the first file dialog.
- **Windows:** the Edge WebView2 Runtime is located via the registry. To avoid
  shipping `WebView2Loader.dll`, appkit calls the runtime's internal
  environment-creation export directly (`createWebViewEnvironment` in
  `lib_windows.go`). That export is undocumented - if it changes, `App.Show` must
  return a clear error, not crash.
- **macOS:** WKWebView. Custom schemes cannot be secure contexts (long-standing
  WebKit bug), so macOS always serves the UI from a transient per-view loopback
  `http://localhost` torn down after the first page load. First-click behavior:
  `FirstMouse` subclasses `acceptsFirstMouse:`; `Focus` beats `Raise` for taking
  back focus without stealing keystrokes.
- **Android:** the system WebView across a JNI bridge to a small Java host
  (package `com.malivvan.appkit`). `WebViewAssetLoader` requires an https origin,
  so `App.FS` is served at `https://appkit.localhost/` (in-process, no open
  ports) instead of `app://`. `GOOS=android` also matches the `linux`/`unix`
  build tags, so the desktop unix files carry `&& !android`. One fullscreen view
  per process; window chrome/reveal/autostart return `ErrUnsupported`.

## Binding semantics

- Dotted paths nest under `window`; **the value's kind alone** dispatches:
  - Go function, 0 args → callable getter (awaitable via `await window.fn`)
  - Go function, 1 arg → callable setter (assignment runs the Go side but yields
    the assigned value)
  - Go function, other arity → plain callable
  - `[2]any{getter, setter}` → readable+writable property
  - Anything else → immutable constant, bound wholesale
- Installation order is deterministic: `App.Bind` first (alphabetical), then
  `View.Bind` (alphabetical). Never Go map order. Everything is `Object.freeze`d;
  the page's own `window` stays untouched.
- Page→Go calls dispatch in order, off the UI thread. Bound functions may return
  nothing, a value, an error, or value+error (the page sees a Promise either way).
  Unawaited rejections rethrow to the console.
- `View.Bind` replaces an `App.Bind` entry of the same name; a nil value in
  `View.Bind` unbinds.
- `events` is reserved (or whatever `App.Events` renames it to).

## Invariants to preserve in tests

- GUI tests: short, self-skipping when no display/engine is available, `-short`
  skippable. Linux: `xvfb-run -a go test ./...`.
- `demo --selftest` covers bridge echo, a bridge-burst performance smoke check,
  all binding forms, events round trip, clipboard, autostart, drag regions,
  stable ids, cross-origin isolation (SharedArrayBuffer), maximize toggle; on
  Android it skips desktop-only checks and exercises the Mobile/Android bridge
  section. Extend it when adding user-visible features.
- Serving `App.FS` returns file bytes verbatim without server-side templating
  (guarded by `TestServeAppFSServesHTMLVerbatim`); dynamic view data is exposed
  through bindings (guarded by `TestViewInfoBindingReplacesTemplateData`).

## Definition of done

```bash
gofmt -l .                                   # must print nothing
go vet ./...                                 # and GOOS=darwin / GOOS=windows
golangci-lint run ./...                      # 0 issues; also GOOS=darwin/windows
go test -race ./...                          # linux
go test -run 'Script|Bridge' -count=1 .      # JS bridge behaviour
make bench                                   # headless IPC benchmark smoke
make check-imports                           # no net/http or crypto/tls imports
make cross cross-bsd                         # full build matrix
make cross-android                           # Android tooling path (CGO_ENABLED=0)
make cmd-build cmd-vet cmd-test              # the separate ./cmd tool module
make update-build update-test                # the separate ./update module
make fcm-build fcm-test                      # the separate ./fcm module
```
