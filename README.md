# appkit

[![Go Reference](https://pkg.go.dev/badge/github.com/malivvan/appkit.svg)](https://pkg.go.dev/github.com/malivvan/appkit)
[![Release](https://img.shields.io/github/v/release/malivvan/appkit.svg?sort=semver)](https://github.com/malivvan/appkit/releases/latest)
[![CI](https://github.com/malivvan/appkit/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/malivvan/appkit/actions/workflows/ci.yml)
[![codecov](https://codecov.io/gh/malivvan/appkit/branch/master/graph/badge.svg)](https://codecov.io/gh/malivvan/appkit)
[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**appkit** builds cross-platform desktop and Android apps in pure Go using the
web engine your operating system already ships: **WKWebView** on macOS,
**WebView2** on Windows, **WebKitGTK** on Linux/BSD, and the **Android System
WebView**. No Chromium or WebKit is bundled, and desktop builds use no cgo -
platform libraries are loaded at runtime through
[purego](https://github.com/malivvan/purego), so every target cross-compiles
from any machine with `go build`.

One declarative Go API gives you:

- frameless, transparent windows with CSS drag regions (or OS chrome with
  `View.Frame`)
- a secure `app://` origin that serves your `io/fs.FS` files verbatim
- typed Go ↔ JavaScript bindings and a two-way event bus
- native dialogs, notifications, system tray, native menus and context menus,
  clipboard, autostart, single-instance locking, open/reveal, and app icons
- an opt-in security model: CSP, default-deny per-window capabilities, scoped
  arguments, native navigation/origin policy, and a per-view bridge token
- a first-class Android backend with a Go `Android.*` API, app events, and a
  build/packaging CLI that produces APKs and Linux/Windows/macOS packages

The full API reference lives on [pkg.go.dev](https://pkg.go.dev/github.com/malivvan/appkit).
This README is the guide to the concepts and the build tooling.

Install the CLI with:

```sh
go install github.com/malivvan/appkit/cmd@latest
```

`go install` names the binary `cmd`; rename it to `appkit` to match the examples
below:

```sh
mv "$(go env GOPATH)/bin/cmd" "$(go env GOPATH)/bin/appkit"
```

## Contents

- [Installation](#installation)
- [Quick start](#quick-start)
- [Supported platforms](#supported-platforms)
- [How appkit works](#how-appkit-works)
- [Core concepts](#core-concepts)
  - [App and lifecycle](#app-and-lifecycle)
  - [Views and windows](#views-and-windows)
  - [Content and the `app://` origin](#content-and-the-app-origin)
  - [Bindings](#bindings)
  - [Events](#events)
  - [Threading](#threading)
- [Security](#security)
- [Window chrome and runtime state](#window-chrome-and-runtime-state)
  - [Window lifecycle and memory](#window-lifecycle-and-memory)
- [Performance](#performance)
- [Desktop services](#desktop-services)
  - [Native dialogs](#native-dialogs)
  - [Clipboard](#clipboard)
  - [Notifications](#notifications)
  - [Systray](#systray)
  - [Single instance](#single-instance)
  - [Autostart](#autostart)
  - [Open and reveal](#open-and-reveal)
  - [App icon](#app-icon)
  - [Multi-window](#multi-window)
  - [Auto-update](#auto-update)
  - [Global shortcuts](#global-shortcuts)
  - [Native menus](#native-menus)
  - [Context menus](#context-menus)
- [Android](#android)
  - [How Android apps run](#how-android-apps-run)
  - [Android Go API](#android-go-api)
  - [App events](#app-events)
  - [Permissions and Services](#permissions-and-services)
  - [Build tool and CLI](#build-tool-and-cli)
  - [Configuration reference](#configuration-reference)
  - [Permissions and signing](#permissions-and-signing)
  - [Toolchain and scaffold layout](#toolchain-and-scaffold-layout)
  - [Release packages](#release-packages)
- [Demo and testing](#demo-and-testing)
- [Benchmarks and measurement](#benchmarks-and-measurement)
  - [Startup measurement (manual procedure)](#startup-measurement-manual-procedure)
  - [Baseline: Go-side IPC benchmarks](#baseline-go-side-ipc-benchmarks)
  - [Memory measurement (manual procedure)](#memory-measurement-manual-procedure)
- [Troubleshooting](#troubleshooting)
- [Contributing](#contributing)
- [Platform scope](#platform-scope)
- [License](#license)

## Installation

**Requirements**

- Go **1.27.1+** for the library, Go **1.27.4+** for the `./cmd` build tool
  module (its packaging dependencies require it).
- On Linux/BSD: a WebKitGTK runtime package (see below).
- On Windows: the Microsoft Edge **WebView2 Runtime** (Evergreen) - already
  present on Windows 11 and most Windows 10 machines.
- On macOS: nothing extra; WKWebView ships with the OS.

```sh
go get github.com/malivvan/appkit@latest
```

**Linux / BSD runtime packages**

appkit picks **WebKitGTK 6.0** (GTK4) when `libwebkitgtk-6.0.so.4` is loadable
and otherwise falls back to **WebKitGTK 4.1** (GTK3). Install whichever stack
your distribution packages:

| Distribution | WebKitGTK 4.1 (GTK3, stable) | WebKitGTK 6.0 (GTK4) |
|---|---|---|
| Debian / Ubuntu | `apt install libwebkit2gtk-4.1-0` | `apt install libwebkitgtk-6.0-4` |
| Fedora / RHEL | `dnf install webkit2gtk4.1` | `dnf install webkitgtk6.0` |
| Alpine | `apk add webkit2gtk-4.1` | `apk add webkit2gtk-6.0` |
| Arch | `pacman -S webkit2gtk-4.1` | `pacman -S webkitgtk-6.0` |
| Gentoo | `emerge -av net-libs/webkit-gtk` (slot 4.1) | (slot 6.0) |
| NixOS | `nix-env -iA nixpkgs.webkitgtk_4_1` | `nix-env -iA nixpkgs.webkitgtk_6_0` |
| FreeBSD | `pkg install webkit2-gtk3` (flavor 4.1) | `pkg install webkit2-gtk4` |
| NetBSD | `pkg_add webkit-gtk41` | not available yet |

Set `APPKIT_BACKEND=webkit2gtk-4.1` or `APPKIT_BACKEND=webkitgtk-6.0` to pin a
specific stack; an unavailable pin logs a warning and falls back to
auto-detection. Never install/load both stacks together in one process - appkit
itself never does.

## Quick start

Create a directory with a Go module, an embedded frontend, and a `main.go`:

```sh
mkdir hello && cd hello
go mod init hello
go get github.com/malivvan/appkit@latest
mkdir frontend
```

**`main.go`**

```go
package main

import (
	"embed"
	"io/fs"
	"log"

	"github.com/malivvan/appkit"
)

//go:embed frontend
var frontend embed.FS

func main() {
	web, err := fs.Sub(frontend, "frontend")
	if err != nil {
		log.Fatal(err)
	}

	app := &appkit.App{
		Name: "Hello",
		FS:   web,
		Exit: true,
	}
	view := &appkit.View{
		Width:  900,
		Height: 600,
		URL:    "app://app/index.html",
	}
	if err := app.Show(view); err != nil {
		log.Fatal(err)
	}
	if err := app.Wait(); err != nil {
		log.Fatal(err)
	}
}
```

**`frontend/index.html`**

```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Hello appkit</title>
  <style>
    html, body { margin: 0; height: 100%; display: grid; place-items: center;
      background: #0f172a; color: #e2e8f0; font-family: system-ui, sans-serif; }
    body { border-radius: 10px; }
  </style>
</head>
<body>
  <h1>Hello from appkit 👋</h1>
</body>
</html>
```

Run it:

```sh
go run .
```

You get a frameless, transparent 900×600 window whose page *is* the chrome.
On Windows, hide the console with `go build -ldflags="-H windowsgui" .`.

**Add a Go function to the page.** Bindings are declarative maps:

```go
view.Bind = map[string]any{
	"app.greet": func(name string) (string, error) {
		return "Hello, " + name + "!", nil
	},
}
```

```html
<button id="greet">Greet</button>
<output id="out"></output>
<script>
  document.getElementById('greet').addEventListener('click', async () => {
    document.getElementById('out').textContent = await window.app.greet('Ada');
  });
</script>
```

Next steps: [Core concepts](#core-concepts) for the full runtime model,
[Security](#security) for the opt-in hardening layer, and [Android](#android) /
[Release packages](#release-packages) for mobile and packaging.

## Supported platforms

| OS | GOARCH | Engine |
|---|---|---|
| Linux | amd64, arm64*, 386, armv7*, armv6*, armv5*, loong64*, ppc64le*, riscv64*, s390x* | WebKitGTK |
| FreeBSD | amd64, arm64* | WebKitGTK |
| NetBSD | amd64, arm64* | WebKitGTK |
| Windows | amd64, arm64*, 386 | WebView2 |
| macOS (darwin) | amd64, arm64* | WKWebView |
| Android | arm64-v8a, armeabi-v7a, x86_64, x86 | System WebView (via the Android build tool / JNI) |

Architectures marked `*` are compile-tested only; reports from real hardware are
welcome. Android builds use the Android NDK and Gradle through the `./cmd` tool;
the JNI bridge is the only cgo in the project.

Desktop shell integration (tray icon/menu, native application menus, pop-up
context menus) is provided by the purego `systray` package; see
[Context menus](#context-menus) for the per-platform support matrix.

## How appkit works

- **No bundled engine.** appkit calls the OS WebView directly: Objective-C
  runtime calls to WKWebView on macOS, COM interop with WebView2 on Windows,
  GTK/WebKitGTK via `dlopen` on Linux/BSD, and a small Java host over JNI on
  Android. Desktop binaries stay small and inherit the OS WebView's update
  cadence.
- **Served content, not `file://`.** With `App.FS` set, pages are served from a
  uniform **`app://`** origin (or an in-process
  `https://appkit.localhost/` origin on Android). Files are served verbatim with
  their MIME types; dynamic data reaches the page through bindings.
- **A kind-dispatched bridge.** `App.Bind` / `View.Bind` maps become page
  functions/properties. The Go value's kind alone chooses the behavior; there is
  no struct walking, method expansion, or tag reflection. Calls travel over the
  engine's native message channel, run off the UI thread in order, and resolve
  Promises on the page.
- **Declarative configuration.** `App` and `View` are configuration structs; the
  first method call (normally `App.Show`) snapshots their settings. Configure
  them before `Show` and treat them as immutable afterwards.
- **Opt-in security.** `App.Security` defaults to appkit's original permissive
  behaviour. `Strict: true` turns on default-deny per-window capabilities, a
  native navigation/origin policy, scoped arguments, and a per-view session
  token; setting `CSP` enables a Content-Security-Policy per backend.

## Core concepts

### App and lifecycle

`*App` is the application: configuration plus a lazily created runtime scope.
Settings are frozen on the first method call (`Show`, `Wait`, `Backend`, ...).

| Field | Type | Meaning |
|---|---|---|
| `Name` | `string` | Application name shown to the OS (dialogs, notifications, tray, autostart label). |
| `ID` | `string` | Stable identity for single-instance mode and autostart. |
| `FS` | `io/fs.FS` | Content published at the `app://` origin (or loopback; see below). |
| `HTTP` | `bool` | Serve `FS` over a temporary loopback `http://localhost` server instead of `app://`. |
| `Exit` | `bool` | Quit the app when the last window closes. |
| `Debug` | `bool` | Enable the platform web inspector for every view (`APPKIT_DEBUG=1` does the same). |
| `Security` | `Security` | Opt-in CSP, capability, navigation and engine-version policy (see [Security](#security)). |
| `Events` | `string` | Rename the page-side events global (default `events`). |
| `Bind` | `map[string]any` | App-wide bindings installed in every view. |
| `Systray` | `*systray.Config` | Systray icon and menu installed for the duration of `Wait`. |
| `Icon` | `[]byte` | App icon as PNG bytes (defaults to the built-in `app.png`). |
| `Exec` | `func(args []string)` | Enables single-instance mode: later launches forward their arguments and exit. |

Methods:

| Method | Description |
|---|---|
| `Show(view *View) error` | Create the window (and start the runtime on first use). Showing an already-shown view raises and focuses it. |
| `Wait() error` | Block in the UI event loop until `Quit()`, or until the last window closes when `Exit` is true. Call it from the goroutine that created the first window. |
| `Quit()` | Ask the UI loop to exit. |
| `Backend() string` | Identifier of the loaded engine: `webkitgtk-6.0`, `webkit2gtk-4.1`, `WKWebView`, `WebView2`, or `android`. |
| `Notify(title, message string) error` | Post a system notification titled with `Name`. |
| `Copy(b []byte) error`, `Paste() ([]byte, error)` | System clipboard. |
| `Open(rawurl string) error` | Open a URL with the OS default handler. Only `http`, `https`, `mailto` and `file` are allowed; anything else returns `ErrScheme`. |
| `Reveal(path string) error` | Show a file/folder in the OS file manager. |
| `Autostart() *Autostart` | Configure launch-at-login (see [Desktop services](#desktop-services)). |

### Views and windows

`*View` declares one window and becomes a live handle after `App.Show`. Desktop
backends support multiple views; Android hosts one fullscreen view per process
(`ErrMultipleViews` for a second).

| Field | Type | Meaning |
|---|---|---|
| `URL` | `string` | First page to load, usually an `app://` URL. |
| `Width`, `Height` | `int` | Initial window size in logical pixels (default 640×480). |
| `State` | `State` | Resizing policy: `StateNone` (default, resizable), `StateMin` (not below Width×Height), `StateMax` (not above), `StateFixed` (not resizable). |
| `Frame` | `bool` | Create an OS-framed, opaque window instead of the default frameless, fully transparent one. |
| `FirstMouse` | `bool` | macOS only: let clicks reach the window while it is unfocused. |
| `Label` | `string` | View label used for `Security` capability matching (default `view-N`). |
| `Debug` | `bool` | Open the web inspector for this view. |
| `Ready` | `func()` | Called once after the first page finishes loading. |
| `Bind` | `map[string]any` | Per-view bindings; same-named entries override `App.Bind`, `nil` unbinds. |

Window handle methods (most require the view to be shown and panic otherwise;
`App`, `Maximized`, `Close`, `Dialog` and the event helpers are safe before
`Show`):

| Method | Description |
|---|---|
| `App() *App` | The managing app, or `nil`. |
| `Navigate(url string)` | Load another page in the view. |
| `Eval(js string)` | Execute JavaScript in the page. |
| `Window(func(unsafe.Pointer))` | Run a function on the UI thread with the native window handle (`NSWindow*` / `HWND` / `GtkWindow*`). |
| `Close()` | Destroy the window and detach it from the app. |
| `Show()`, `Hide()`, `Maximize()`, `Unmaximize()`, `Minimize()`, `Unminimize()`, `Maximized() bool` | Window visibility and state. `Hide` removes both screen and taskbar/dock entry. |
| `Focus(raise bool)`, `Raise()` | Focus the window (optionally raising it first). |
| `Dialog(opts dialog.Options) ([]string, error)` | Native file/folder dialog. |
| `On(name, handler) (cancel func())`, `Off(name)`, `Emit(name, data...) error` | Page/Go events. |

**Geometry is immutable after `Show`.** Wayland and GTK4 disagree on client-side
move/resize, so there is no unified runtime resize API. Set `Width`/`Height` at
creation; later, use `View.Window` to call the platform API directly if you
really need it.

### Content and the `app://` origin

Assign an `io/fs.FS` to `App.FS` and pages are served at **`app://`** - a
secure, portless origin with the isolation headers attached wherever the
backend can set response headers (macOS/loopback, WebView2, Android). On macOS
WKWebView cannot make a custom scheme a secure context, so appkit
transparently serves `App.FS` from a transient per-view `http://localhost`
server instead and rewrites `app://` URLs to it. `App.HTTP = true` opts into
the same loopback mode on other platforms. `SharedArrayBuffer` is available on
every backend (`crypto.subtle`, `getUserMedia`, `localStorage` included).

Request `app://app/index.html` (or `app://app/` for `index.html`) to load a file;
the URL path is resolved inside `App.FS` (`index.html`, `app.css`, ...). HTML and
other assets are served **verbatim** with a MIME type based on the extension -
server-side templating is intentionally not built in.

To pass view or app metadata to the page, bind a custom function. For example,
the values that a page template used to receive (`App.Name`, `View.URL`,
`View.Width`, `View.Height`) can be exposed as a binding and rendered by the page:

```go
view.Bind = map[string]any{
	"view.info": func() map[string]any {
		return map[string]any{
			"app":    app.Name,
			"url":    view.URL,
			"width":  view.Width,
			"height": view.Height,
		}
	},
}
```

```html
<h1 id="title"></h1>
<p id="meta"></p>
<script>
  const info = await window.view.info();
  document.getElementById('title').textContent = info.app;
  document.getElementById('meta').textContent =
    `${info.url} - ${info.width}x${info.height}`;
</script>
```

Because the data arrives as JSON and is written through DOM APIs such as
`textContent`, escaping markup is the page's responsibility.

A MIME map covers HTML, CSS, JS/MJS, JSON, text, SVG, PNG/JPEG/GIF/ICO, WOFF/WOFF2
and WASM; unknown extensions are `application/octet-stream`.

### Bindings

`App.Bind` (app-wide) and `View.Bind` (per-view) are maps from dotted names to
Go values, exposed under `window` on the page. A name like `app.theme` becomes
`window.app.theme`. The **kind** of the Go value alone determines the binding:

| Go value | Page behavior |
|---|---|
| `func() T`, `func() (T, error)`, `func() error` (0 arguments) | **Callable getter**: `await window.fn()` and `await window.fn` both run it (a `then` is attached so value reads work). |
| `func(V) T` (1 argument) | **Callable setter**: calling `window.fn(v)` and assigning `window.fn = v` both run it with `v`; the assignment expression yields `v`. |
| `func(A, B) T` (other arity, optional variadic) | **Plain callable**: `await window.fn(a, b)`. |
| `[2]any{getter, setter}` | **Accessor property**: reading runs the getter, assigning runs the setter. |
| Any other JSON-encodable value | **Immutable constant**: assigned and frozen when bound (objects and nested objects are frozen recursively). |

```go
// Go
view.Bind = map[string]any{
	"app.version": "1.2.3",                                  // constant
	"app.greet":   func(name string) string { return "Hi, " + name },
	"app.count":   func() (int, error) { return nextCount(), nil }, // getter (awaitable)
	"app.mark":    func(v string) error { return setMark(v) },      // callable setter
	"app.theme":   [2]any{getTheme, setTheme},                      // accessor property
}
```

```js
// Page
window.app.version;                // "1.2.3" (frozen)
await window.app.greet("Ada");     // "Hi, Ada"
await window.app.count();          // getter via call
await window.app.count;            // getter via value
window.app.mark("x");              // callable setter
await (window.app.mark = "x");     // assignment also runs the setter
await window.app.theme;            // getter
window.app.theme = "dark";         // setter
```

Semantics worth knowing:

- **Validation.** Names are validated at `App.Show`: no empty or whitespace
  segments, no NUL, no collision with `window.*` built-ins, appkit internals
  (`__webview__`, `__appkit*`) or the events global, and a leaf and its
  namespace cannot both be bound. Bad names fail `App.Show` loudly.
- **Ordering.** App.Bind entries install first (alphabetical), then View.Bind
  (alphabetical); Go map iteration order is never visible to the page.
- **Immutability.** Everything appkit creates is `Object.freeze`d; the page's
  own `window` object is never frozen or walked.
- **Calls.** Page→Go calls dispatch in order off the UI thread. Results are
  JSON; a returned error rejects the Promise. Unawaited rejections are re-thrown
  on a later task so failures surface in the console.
- **No generic dispatch.** Only explicitly bound names are reachable from the
  page; there is no `invoke(method)` escape hatch.

**Payloads and batching.** Each page→Go call is JSON over the engine's native
message channel. Small request/response calls are fast; these habits keep them
that way:

- Combine related reads into one bound function that returns a struct/slice
  instead of several sequential `await` round-trips.
- Keep individual payloads small (well under ~100 KB). Avoid returning large
  `[]byte` blobs through JSON: Go marshals a byte slice as a JSON array of
  numbers.
- Push state changes from Go with [events](#events) instead of polling a
  binding with `setInterval`; events wake the page only on change.
- Bursts of Go→page replies are coalesced into one script evaluation per view,
  and replies carry raw JSON (no extra encode/decode round trip).

### Events

Every view has a two-way pub/sub bridge. On the Go side:

```go
cancel := view.On("greet", func(args ...json.RawMessage) {
	var msg string
	if len(args) > 0 {
		_ = json.Unmarshal(args[0], &msg)
	}
	log.Printf("page said: %s", msg)
})
defer cancel()

view.Off("greet")                  // remove every handler for "greet"
_ = view.Emit("hello", "from Go")  // deliver to Go + page listeners
```

On the page (`window.events`, rename with `App.Events`):

```js
const off = events.on("hello", (msg) => console.log(msg));
events.emit("greet", "hi from JS"); // delivered to page listeners and Go
off();                              // or events.off("hello") / events.off("hello", fn)
```

Go handlers receive JSON arguments as `json.RawMessage` values and page
handlers receive decoded JavaScript values; the payload is delivered to every
listener on both sides exactly once. Handlers run on the goroutine that emitted
(Go `Emit`) or received (page `events.emit`) the event; subscription APIs are
goroutine-safe. The page→Go bridge name `__appkit_event__` is reserved.

Prefer events over polling: emit from Go when state changes instead of calling
a bound getter from `setInterval`, which wakes both sides on every interval.

### Threading

- The goroutine that calls `App.Show` for the first window is pinned to the OS
  UI thread. Call `App.Show`, the direct window methods, and `App.Wait` from
  that goroutine.
- From background goroutines, re-enter the UI thread with
  `view.Window(func(wnd unsafe.Pointer) { ... })`, or use the goroutine-safe
  helpers (`View.On`/`Off`/`Emit`, `View.Dialog`, and window controls that
  dispatch to the UI thread internally). When in doubt, hop onto the UI thread
  with `View.Window`.
- There is no exported `Dispatch`; the internal engine dispatches for you.
- `APPKIT_DEBUG=1` (or `App.Debug`/`View.Debug`) opens the platform developer
  tools (`WEBVIEW2_DEBUG=1` enables appkit's Windows engine logging).

## Security

`App.Security` is an opt-in hardening surface. Its zero value preserves the
original permissive behaviour (every `App.Bind` entry is callable from every
view, no CSP, no navigation policy). Set `Strict: true` to enable the
default-deny model.

| Field | Type | Meaning |
|---|---|---|
| `Strict` | `bool` | Enable default-deny capabilities, native navigation/origin policy, argument scopes and the session token. |
| `CSP` | `string` | Production Content-Security-Policy value. Empty disables CSP. |
| `DevCSP` | `string` | Replaces `CSP` while `App.Debug` is on (development builds). |
| `AllowedOrigins` | `[]string` | Extra `scheme://host[:port]` origins. Navigating to one is cancelled in the view and opened in the system browser. |
| `Capabilities` | `[]Capability` | Per-window permission grants (Default deny: a view whose label matches no capability has no bindings and no events bridge). |
| `MinWebViewVersion` | `string` | Minimum engine version (dotted numeric, e.g. `"120.0.0"`); enforced on Windows and Android, skipped where no cheap version API exists (Linux/macOS). |

```go
app.Security = appkit.Security{
	Strict: true,
	CSP: "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
		"connect-src 'self'; object-src 'none'; base-uri 'self'",
	DevCSP: "", // e.g. relax script-src while App.Debug is on
	AllowedOrigins: []string{"https://docs.example.com"},
	MinWebViewVersion: "120.0.0",
	Capabilities: []appkit.Capability{{
		Windows: []string{"main"}, // glob-matched against View.Label
		Permissions: []appkit.PermissionGrant{
			{Identifier: "app.greet"},
			{Identifier: "fs.read", Allow: []appkit.ScopeGlob{"$APPCONFIG/**"}},
			{Identifier: "events"}, // grants the events bridge
		},
	}},
}
view := &appkit.View{Label: "main", URL: "app://app/index.html"}
appkit.RegisterScope("fs.read", []int{0}, nil) // arg 0 is a path
```

What each control does:

- **Capabilities (`Strict`).** A view's `Label` (from `View.Label`, default
  `view-N`) is glob-matched against `Capability.Windows`; `Platforms`
  optionally restricts a capability to `runtime.GOOS` values. Matching
  capabilities grant binding names (`Identifier`: a dotted binding name, `"*"`
  for every binding, or `"events"` for the pub/sub bridge). Bindings that are
  not granted are never installed in that view; live `Bind` calls for
  disallowed names error. Invalid capability config fails `App.Show`.
- **Argument scopes.** `RegisterScope(name, pathArgs, urlArgs)` declares which
  arguments of a binding are path-shaped or URL-shaped. For strict views each
  declared argument is checked against the granting capability's `Allow`/`Deny`
  globs before the handler runs; `Deny` wins over `Allow`, and an empty `Allow`
  with a non-empty `Deny` means "everything except Deny". Path globs support
  `$APPCONFIG`, `$APPLOCALDATA`, `$APPDATA`, `$APPCACHE`, `$HOME`, `$TMP`, `*`
  and `**`; URL globs are `scheme://host[:port]/path` with wildcards in host
  labels and path segments. Scopes validate the declared string; handlers stay
  responsible for resolving symlinks and enforcing final filesystem policy.
- **CSP.** Emitted as a `Content-Security-Policy` response header on the
  loopback server (macOS / `App.HTTP`), the WebView2 scheme handler, and the
  Android asset loader. WebKitGTK's `app://` scheme cannot carry response
  headers, so on Linux/BSD it is injected as a document-start `<meta>` CSP
  (enforcing every directive except `frame-ancestors`, `report-uri`, `sandbox`).
  appkit's own bridge/events/region scripts are native user scripts and are not
  subject to page CSP.
- **Navigation/origin policy.** Under `Strict`, each backend's native
  navigation handler (WebKitGTK `decide-policy`, WKWebView
  `WKNavigationDelegate`, WebView2 `AddNavigationStarting`, Android
  `shouldOverrideUrlLoading`) allows only the view's own content origin in
  place. `AllowedOrigins` are opened externally and cancelled; any other origin
  - including `javascript:` and `data:` top-level navigations - is cancelled and
  **revokes** the view's bridge (clears bindings, drops events). On Android the
  Java bridge additionally checks the current top-level origin on every call
  and detaches/re-attaches the JS interface around navigation.
- **Session token.** Strict views embed a random per-view token as
  `window.__appkit_session__` in the bridge init script; every bridge call must
  carry it.
- **Engine floor.** `MinWebViewVersion` compares against the WebView2 registry
  version on Windows and the installed WebView package on Android; Linux and
  macOS update through the OS and skip the check.
- **Out of scope by design:** iframe payload isolation/encryption, automatic CSP
  nonce/hash generation for arbitrary bundles, and OS-level sandboxing.
  Same-origin subframes are treated as trusted app content.

The bundled `demo` enables `Strict`, a baseline CSP, and an explicit capability
list for its `main` label - a good template to copy from.

## Window chrome and runtime state

Windows are **frameless and fully transparent by default**: no title bar, no OS
decorations, and transparent pixels reveal the desktop behind the window. The
page draws its own chrome and marks movable regions in CSS:

```css
#titlebar { -app-region: drag; }
#titlebar button { -app-region: no-drag; }
```

appkit tracks these boxes live (including scrolling, resizing and DOM changes),
uses them for window dragging, and treats the window edges as resize handles
unless `StateFixed` is set. Double-clicking a drag region toggles maximize.
Legacy spellings `-webkit-app-region` and `-webview-app-region` are accepted.
Mark interactive children `no-drag` or clicks are swallowed by the drag region.

Set `View.Frame = true` for an ordinary OS-framed opaque window.

Window controls (`Show`, `Hide`, `Maximize`/`Unmaximize`,
`Minimize`/`Unminimize`, `Focus(raise)`, `Raise`, `Maximized`, `Eval`,
`Navigate`) are safe to call directly where documented on pkg.go.dev; from
background goroutines, `View.Window` is always the safe way to run UI work.
`View.Focus(true)` raises and focuses; on macOS prefer `Focus` over `Raise`
when taking focus back without stealing keystrokes. `View.FirstMouse` opts into
first-click passthrough on an unfocused window (opt in deliberately - the
default protects destructive UI from stray activation clicks).

### Window lifecycle and memory

Resident WebView count - not idle time - drives memory. Each WKWebView is a
separate WebContent process, WebView2 has a per-window GPU/renderer cost, and
hiding a window returns nothing; destroying it reclaims its memory. Pick a
policy per window type:

| Window type | Policy |
|---|---|
| Frequently used (main) | Keep resident; `Hide()` / `Show()` to toggle. |
| Infrequently used (settings, dialogs) | `Close()` to destroy the WebView when done and recreate on next open. |
| Must reopen instantly | `Hide()` and pause page timers/animations. |
| Sub-views | Use an SPA route inside one window (one WebView total). |

Also keep compositor layers bounded: avoid `backdrop-filter` on root elements
and don't leave per-element `will-change` / `translateZ(0)` on long-lived
elements. On Linux, WebKitGTK uses the document-viewer cache model and a 512 MB
web-process memory-pressure limit in appkit.

## Performance

appkit inherits the structural WebView wins: the OS engine is used directly,
nothing is bundled, and desktop builds use no cgo. The runtime keeps overhead
off the WebView path:

- **Startup.** The engine stack loads lazily on the first `App.Show`; simple
  services (`Copy`, `Paste`, `Notify`, `Open`, `Reveal`) do not initialize the
  WebView engine. App-icon installation and tray-icon scaling run on a
  background goroutine after the first view is wired instead of on the startup
  path.
- **IPC replies.** Binding results are embedded as raw JSON expressions (no
  second JSON encode on Go, no `JSON.parse` on the page), and bursts of replies
  are coalesced into one script evaluation per view.
- **Assets.** Linux/BSD serve `app://` responses by handing pinned Go bytes
  directly to WebKit's memory stream (no per-response body copy); the Android
  asset loader reuses a static response-header map.
- **Memory / lifecycle.** The [window lifecycle policy](#window-lifecycle-and-memory)
  is explicit; on WebKitGTK appkit selects the document-viewer cache model and
  a web-process memory-pressure limit so a runaway page is killed instead of
  OOMing the host.
- **Rendering.** Hardware-accelerated compositing is preserved: on NVIDIA
  systems appkit sets the narrow `__NV_DISABLE_EXPLICIT_SYNC=1` workaround
  (override with `APPKIT_GPU_PROFILE=auto|nvidia|amd|intel|none`) and never
  disables the DMABuf renderer or compositing globally. On Android the app is
  hardware-accelerated with a high render priority and a bound/waived renderer
  priority policy, and recreates the activity on renderer loss.

Measurement: `make bench` runs the headless Go IPC benchmarks (smoke mode in
CI), `go test -run TestBridgeJSMicroBench -v .` runs the Node bridge
micro-benchmark, and [Benchmarks and measurement](#benchmarks-and-measurement)
documents the manual startup-breakdown and memory-soak procedures.
`./demo --selftest` includes a bridge-burst performance smoke check.

Deliberately out of scope for now: raw `ArrayBuffer` binary return paths, a
streaming channel primitive, a `View`-level hidden-until-ready flag (call
`view.Hide()` immediately after `Show` and `view.Show()` in `View.Ready` until
one exists), WebView2 suspend/resume, and caching static assets.

## Desktop services

### Native dialogs

Drag-and-drop native file/folder pickers via `View.Dialog` (or the `dialog`
package directly). Returns chosen paths, or `nil` when cancelled:

```go
import "github.com/malivvan/appkit/dialog"

paths, err := view.Dialog(dialog.Options{
	Type:      dialog.TypeOpen, // TypeOpenMultiple, TypeSave, TypeDirectory
	Title:     "Pick an image",
	Directory: "/home/me/Pictures",
	Filename:  "output.png",              // for TypeSave
	Filters:   []dialog.FileFilter{{Name: "Images", Extensions: []string{"png", "jpg"}}},
})
```

`dialog.Open(opts)` returns the same result without a view handle. Extensions
and filters are case-insensitive; leading dots and `*` are normalized.

### Clipboard

```go
_ = app.Copy([]byte("hello"))
b, err := app.Paste()
```

### Notifications

`App.Notify(title, message)` posts a notification named after `App.Name`. The
`notify` package exposes the full surface:

```go
import "github.com/malivvan/appkit/notify"

_ = notify.Show("My App", "Build finished", "All tests passed")
_ = notify.ShowOpts("My App", "Title", "Body", notify.Options{
	IconData: pngBytes,             // or Icon: "/path/to/icon.png" (not both)
	Urgency:  notify.UrgencyNormal, // Low / Normal / Critical
})
_ = notify.Alert("My App", "Urgent", "Something needs attention")
_ = notify.Beep(notify.DefaultFreq, notify.DefaultDuration) // Hz, ms
```

Unsupported environments return `notify.ErrUnsupported`; a platform without a
working notification mechanism returns `notify.ErrUnavailable` (for example
macOS requires a bundled `.app` the user granted Notification permission).

### Systray

`github.com/malivvan/appkit/systray` puts a declarative icon and menu in the OS
tray/menu bar. `App.Systray` is installed for the duration of `App.Wait`:

```go
app.Systray = &systray.Config{
	Tooltip: "My App",
	OnClick: func() { view.Show() },
	Items: []systray.Item{
		{Label: "Show", OnClick: func() { view.Show(); view.Focus(true) }},
		{Label: "Hide", OnClick: func() { view.Hide() }},
		{Separator: true},
		{Label: "Auto-start", Checkbox: true, Checked: true, OnClick: toggleAutostart},
		{Label: "More", Submenu: []systray.Item{{Label: "Quit", OnClick: app.Quit}}},
	},
}
```

`systray.Config` also has `Title`, `OnDoubleClick`, `OnRightClick`. The shared
`systray.Item` fields and the full tray/menu/context-menu platform matrix are
documented under [Context menus](#context-menus). For manual control use
`systray.Set(id, icon, cfg)`, `systray.Run(...)`, `systray.Stop()`,
`systray.Remove()`, `systray.Bounds()`. Linux uses D-Bus StatusNotifierItem with
`com.canonical.dbusmenu`, so tray icons and menus work on every freedesktop
desktop. Only one tray per process: a second `Set`/`Run` returns
`systray.ErrAlreadyRunning`; unsupported platforms return
`systray.ErrUnsupported`.

### Single instance

Set `App.ID` and `App.Exec`:

```go
app.ID = "com.example.myapp"
app.Exec = func(args []string) {
	// Called in the running instance with the later launch's arguments.
}
```

A second launch connects over a Unix socket (Linux/BSD/macOS) or named pipe
(Windows), forwards `os.Args[1:]` to `Exec` in the primary instance, and exits
successfully. Pass `--new-instance` to bypass the check entirely. `App.ID` is
required when `App.Exec` is set.

### Autostart

```go
a := app.Autostart()
_ = a.Enable("--minimized") // installs login entry; args passed on each launch
a.Enabled()                 // true when registered
a.Path()                    // on-disk entry path ("" when disabled)
a.Backend()                 // smappservice, launchagent, registry-run, xdg-autostart
_ = a.Disable()
```

Without an `App.ID` the entry is named from a slug of `App.Name` (or the
executable name). Unsupported platforms return `appkit.ErrAutostartNotSupported`.

### Open and reveal

```go
_ = app.Open("https://example.com") // http, https, mailto, file
_ = app.Reveal("/path/to/file.txt") // show in the OS file manager
```

`App.Open` returns `appkit.ErrScheme` for any other scheme.

### App icon

`App.Icon` takes PNG bytes for the icon shown by the OS/tray (empty falls back
to the built-in `app.png`). `appkit.EmbeddedIcon()` returns the built-in PNG and
`appkit.ScaleIconPNG(png, size)` scales an icon to a square PNG. On Windows the
app icon is read from the executable resources (packaging embeds it); runtime
setting is best-effort.

### Multi-window

Desktop backends support **multiple views per `App`**: call `App.Show` again
with a new `*View` and it opens another window. Each view has its own `Bind`
(and inherits `App.Bind`), its own events bridge, its own `URL`, independent
`Eval`/`Navigate`/`Close` handles and geometry/state. Showing an already-shown
view re-reveals it instead of creating a duplicate.

```go
main := &appkit.View{Label: "main", Width: 900, Height: 600, URL: "app://app/index.html"}
if err := app.Show(main); err != nil { /* ... */ }

settings := &appkit.View{
	Label:  "settings",
	Width:  420,
	Height: 300,
	URL:    "app://app/settings.html",
	Bind:   map[string]any{"settings.save": saveSettings},
}
// App.Show is called from the goroutine that owns the UI thread; from a
// background goroutine run it through main.Window(func(unsafe.Pointer) { ... }).
if err := app.Show(settings); err != nil { /* ... */ }
```

Notes:

- With `App.Security.Strict`, each view's `Label` is matched against
  `Capability.Windows`; give a secondary view its own capability entry (and
  permissions) or it gets no bindings/events. See the demo's `secondary` view
  (`demo/assets/secondary.html`) for a worked example with independent bindings
  and events.
- `App.Exit` quits when the **last** window closes; `View.Close()` destroys one
  window's WebView. See [Window lifecycle and memory](#window-lifecycle-and-memory)
  - resident WebView count drives memory, so close infrequently used windows.
- Android hosts a single fullscreen view; a second `App.Show` returns
  `ErrMultipleViews`.

### Auto-update

appkit ships a self-contained updater, `github.com/malivvan/appkit/update`, that
checks GitHub Releases, compares semver, verifies an **ed25519** signature, and
atomically replaces the running binary (with rollback). The library module stays
free of `net/http`/`crypto/tls`: the HTTPS transport lives in the separate
`update` module (the same pattern as `fcm/`), while signing uses `crypto/ed25519`
via `appkit update`. The **private key never ships** - it lives in a GitHub
repository secret, and the **public key** authenticates your app.

#### 1. One-time key setup

```sh
# Generate an ed25519 keypair: prints the PUBLIC key (hex) and writes the
# PRIVATE key seed (hex, mode 0600) to update-key.hex.
appkit update keygen --out update-key.hex

# Print the public key for an existing private key at any time:
appkit update public --key update-key.hex
```

- Store the **private key** in the GitHub repository secret
  `APPKIT_PRIVATE_KEY` (Settings → Secrets and variables → Actions).
- Paste the **public key** into `appkit.yml`:

```yaml
update:
  public_key: <64-hex-char public key from keygen>
  repo: owner/repo          # GitHub Releases source
  channel: stable           # stable (default) | beta (includes prereleases)
```

Do not commit `update-key.hex` (add it to `.gitignore`, or delete it after
copying it into the secret).

#### 2. Sign release binaries in CI

Sign every desktop binary you attach to a GitHub release. The command writes
`<binary>.sig` (the hex ed25519 signature of the binary bytes):

```sh
appkit update sign --file dist/myapp_linux_amd64        # -> myapp_linux_amd64.sig
appkit update sign --file dist/myapp_windows_amd64.exe  # -> .exe.sig
appkit update sign-dir --dir dist                       # sign a whole directory
appkit update verify --file dist/myapp_linux_amd64 \
  --sig dist/myapp_linux_amd64.sig --public <hex public key>
```

`--key FILE` overrides the key source; otherwise `APPKIT_PRIVATE_KEY` is
read from the environment, so CI needs no key file. A typical tagged-release job
in `.github/workflows/ci.yml` signs the artifacts and uploads the binaries with
their `.sig` files:

```yaml
- name: Sign release binaries
  env:
    APPKIT_PRIVATE_KEY: ${{ secrets.APPKIT_PRIVATE_KEY }}
  run: go run ./cmd update sign-dir --dir dist
- uses: softprops/action-gh-release@v2
  with:
    files: |
      dist/myapp_linux_amd64
      dist/myapp_linux_amd64.sig
      dist/myapp_darwin_universal
      dist/myapp_darwin_universal.sig
      dist/myapp_windows_amd64.exe
      dist/myapp_windows_amd64.exe.sig
```

Asset names must match the updater's pattern - by default
`{name}_{goos}_{goarch}` (plus `.exe` on Windows) - or override it with
`update.asset` in `appkit.yml` / `update.Options.AssetPattern` (tokens:
`{name}`, `{goos}`, `{goarch}`, `{version}`). Each release needs a matching
`<asset>.sig` asset.

#### 3. Use the updater at runtime

```go
//go:build !android

import (
	"context"
	"log"
	"os"

	"github.com/malivvan/appkit/update"
)

// version is injected at build time: -ldflags "-X main.version=1.2.3"
var version = "0.0.0"

func checkForUpdate(pubKeyHex string) {
	pub, err := update.DecodePublicKey(pubKeyHex)
	if err != nil {
		log.Printf("update: %v", err)
		return
	}
	m := update.New(update.Options{
		PublicKey: pub,
		Repo:      "owner/repo",
		Current:   version,
		Name:      "myapp", // asset name prefix, e.g. myapp_linux_amd64
		Channel:   "stable",
	})
	rel, err := m.Check(context.Background())
	if err != nil {
		log.Printf("update check: %v", err)
		return
	}
	if rel == nil {
		return // already up to date
	}
	if err := m.ApplyAndRestart(context.Background(), rel); err != nil {
		log.Printf("update apply: %v", err)
		return
	}
	os.Exit(0) // the new binary has been launched
}
```

`Check` returns the newest release newer than `Current` that carries assets for
this platform (or `nil` when up to date). `Manager.Apply` downloads the binary
and its `.sig`, verifies the ed25519 signature (and optional SHA-256), then
atomically replaces the install path while keeping the previous binary as
`<exe>.old`. `Manager.Rollback` restores `<exe>.old`; `Manager.ApplyAndRestart`
also launches the new binary with the current arguments. Inject the running
version with `-ldflags "-X main.version=..."` (the CLI's own `version` variable
uses the same pattern).

#### Security model and caveats

- **ed25519 trust root.** The signature covers the exact binary bytes; the
  private key only ever lives in CI. An invalid signature never replaces the
  binary.
- **Separate module.** The library module never imports `net/http`/`crypto/tls`
  (`make check-imports` stays green); only `github.com/malivvan/appkit/update`
  (its own Go module) does.
- **Atomic replace + rollback.** Unix replaces via same-directory rename;
  Windows renames the running `.exe` aside then moves the new one in; `<exe>.old`
  is kept for `Rollback`.
- **macOS `.app` bundles.** Replacing the binary inside a signed/notarized `.app`
  breaks its signature - re-sign/notarize after updating, or ship raw binaries.
- **GitHub rate limits / private repos.** Set `GITHUB_TOKEN` (or
  `update.Source{Token: ...}`) for authenticated API access.
- **No telemetry or silent network.** `Check`/`Apply` run only when you call
  them.

### Global shortcuts

`github.com/malivvan/appkit/shortcut` registers system-wide hotkeys. It is purego
(no cgo); the native behaviour is ported from `golang.design/x/hotkey` rather
than depending on it (that package uses cgo on macOS/Linux).

```go
import "github.com/malivvan/appkit/shortcut"

unreg, err := shortcut.Register(shortcut.Hotkey{
	Mods: []shortcut.Modifier{shortcut.ModCtrl, shortcut.ModShift},
	Key:  shortcut.KeyF10,
}, func() {
	// Runs on the shortcut pump goroutine / main run loop; re-enter the UI
	// with view.Window(...) or the goroutine-safe View methods.
	_ = view.Emit("app:hotkey", "F10")
})
if err != nil {
	// errors.Is(err, shortcut.ErrUnsupported) on Wayland/BSD;
	// macOS returns an error until Accessibility/Input Monitoring is granted.
}
defer unreg()
```

- **macOS:** Carbon `RegisterEventHotKey`; requires the Accessibility / Input
  Monitoring permission (a clear error is returned when registration fails).
- **Windows:** `RegisterHotKey` on a locked OS thread with a `WM_HOTKEY`
  message pump.
- **Linux:** X11 `XGrabKey`. **Wayland** and the BSDs return
  `shortcut.ErrUnsupported`.
- Handlers run off the appkit UI thread on Windows/Linux (a dedicated pump
  goroutine) and on the main run loop on macOS; use `View.Window` or the
  goroutine-safe `View` methods to touch UI.

### Native menus

`github.com/malivvan/appkit/systray` also installs native application menus and
pop-up context menus: the tray, native menus and context menus share one `Item`
model and one purego implementation (no cgo; the native behaviour is ported
from `glaze/menu` rather than depending on it).

```go
import "github.com/malivvan/appkit/systray"

items := []systray.Item{
	{Label: "File", Submenu: []systray.Item{
		{Label: "New", Key: "Ctrl+N", OnClick: func() { /* ... */ }},
		{Separator: true},
		{Label: "Quit", Key: "Cmd+Q", OnClick: app.Quit},
	}},
	{Label: "View", Submenu: []systray.Item{
		{Label: "Dark mode", Checkbox: true, Checked: true, OnClick: toggleDark},
	}},
}
_ = systray.SetMenu("app", items) // macOS: global menu bar
defer systray.RemoveMenu()
```

- **macOS:** builds `NSMenu`/`NSMenuItem` and installs the global menu bar
  (`NSApplication.mainMenu`). Accelerators (`Key`) map to `keyEquivalent`
  (single characters) and modifier masks.
- **Windows:** a menu bar is per-window. Use `systray.AttachMenu(hwnd, items)`
  with the `HWND` from `View.Window(func(wnd unsafe.Pointer) { ... })`; it is only
  visible on an OS-framed window (`View.Frame = true`). Clicks dispatch via a
  window-proc `WM_COMMAND` subclass, checkbox state updates in place, and
  accelerator text is shown (`Label<TAB>Key`) but not wired into an accelerator
  table. `systray.SetMenu` returns an error directing you to `AttachMenu`.
- **Linux/BSD/Android:** `SetMenu`/`AttachMenu` return `systray.ErrUnsupported` -
  use the systray tray menu plus an in-page menu bar there.

### Context menus

`systray.ShowContextMenu(items)` pops up a native context menu at the pointer;
`systray.ShowContextMenuAt(items, x, y)` opens it at top-left-origin screen
pixels. Both block until the menu is dismissed and run the selected item's
`OnClick` before returning; call them on the goroutine that owns the window or
platform UI loop.

```go
_ = systray.ShowContextMenu([]systray.Item{
	{Label: "Copy", Key: "Ctrl+C", OnClick: copySelection},
	{Label: "Paste", Key: "Ctrl+V", OnClick: pasteClipboard},
	{Separator: true},
	{Label: "Inspect", OnClick: openInspector},
})
```

The tray menu, native application menu and context menu share `systray.Item`:
`Label`, `Icon []byte`, `Key`, `Checkbox`, `Checked`, `Disabled`, `Separator`,
`Submenu`, `OnClick`. Icons render in macOS menus and Linux tray menus; Windows
menus are text-only.

| Feature | macOS | Windows | Linux/BSD | Android |
|---|---|---|---|---|
| Systray icon and menu | `NSStatusItem` | `Shell_NotifyIcon` + popup menu | D-Bus StatusNotifierItem + `com.canonical.dbusmenu` | `ErrUnsupported` |
| Application menu bar | Global `NSMenu` (`SetMenu`/`AttachMenu`) | Per-window `AttachMenu` | `ErrUnsupported` (use tray/in-page menus) | `ErrUnsupported` |
| Context menu | `NSMenu` pop-up | `TrackPopupMenu` | `ErrUnsupported` (use tray/in-page menus) | `ErrUnsupported` |

Unsupported platforms return `systray.ErrUnsupported`.

## Android

### How Android apps run

Android is a first-class backend with the same `App`/`View`/bindings/events
API. appkit compiles your Go app to `libappkit.so` and hosts it in a small
generated Java shell (package `com.malivvan.appkit`) that owns a fullscreen
`android.webkit.WebView`:

- `App.FS` is served in-process through `WebViewAssetLoader` at
  **`https://appkit.localhost/`** (no open ports). `app://` URLs are rewritten
  to that origin automatically.
- Only one fullscreen view per process is supported; `ErrMultipleViews` is
  returned for a second. Window chrome operations are no-ops; `App.Reveal` and
  autostart return `ErrUnsupported`. `App.Backend()` is `"android"`.
- The build tool injects `appkit.RegisterAndroidMain(main)` into your package
  via an overlay, so the Java host invokes your `main()` at startup.
- On `App.Show`, the Java host injects the bridge runtime script at document
  start; bindings/events behave exactly as on desktop.

### Android Go API

The Android-only API lives in files compiled with `GOOS=android`
(`appkit.Android`, `appkit.OnAppEvent`, and the `appkit.Event*` constants). Keep
references to them in `//go:build android` files (see
`demo/platform_android.go`) so desktop builds stay portable.

`appkit.Android` is a singleton with native capabilities:

| Group | Methods |
|---|---|
| System / UI | `SafeAreaJSON() string` (`{top,bottom,left,right}` px), `SetBrightness(pct int)`, `BrightnessJSON() string`, `AppInfoJSON() string` (`{name,version,build,bundleId}`), `SetOrientation("portrait"\|"landscape"\|"auto")`, `OrientationJSON() string`, `SetStatusBar(json)` (`{"style":"light\|dark\|default","hidden":bool,"color":"#RRGGBB"}`), `SetKeyboardWatch(bool)` (emits `common:keyboard`), `SetScreenProtect(bool)` (FLAG_SECURE) |
| Actions | `Share(json)` (`{"text","url"}`), `OpenURL(url)`, `SetKeepAwake(bool)`, `SetTorch(bool)`, `Haptic(type)` (`impact-light\|impact-medium\|impact-heavy\|success\|warning\|error\|selection`), `Speak(text)`, `StopSpeak()`, `BiometricAuthenticate(reason)` (emits `common:biometric`), `Notify(json)` (`{"title","body"}`) |
| Sensors / hardware | `GetLocation()` (emits `common:location`), `SetMotion(bool)` (streams `common:motion`), `SetProximity(bool)` (emits `common:proximity`) |
| State / storage | `StorageJSON() string` (`{free,total}`), `StoragePath() string`, `PowerJSON() string` (`{level,charging,lowPower}`), `NetworkJSON() string` (`{connected,type}`), `SecureSet(key, value) error`, `SecureGet(key) (string, bool, error)`, `SecureDelete(key) error` (encrypted preferences) |
| Permissions | `CheckPermission(key) bool`, `RequestPermission(key)` (emits `common:permission`), `RequestPermissions(keys ...string)` |
| Camera / background | `CapturePhoto(json)`, `CaptureVideo(json)` (emit `common:capture`), `StartForegroundService(json)`, `StopForegroundService()`, `AcquireWakeLock(timeoutMs int)`, `ReleaseWakeLock()`, `RequestIgnoreBatteryOptimization()`, `IsIgnoringBatteryOptimizations() bool`, `KeepAlive(json)` (`{"title","text","wakeLock":bool,"battery":bool}`) |
| Accessibility | `PerformGlobalAction(action)` (`back/home/recents/notifications/quicksettings/power/lock/screenshot`), `DispatchGesture(json)` (`{"gestures":[{"type":"tap\|swipe\|longpress",...}]}`), `AccessibilitySnapshot() string`, `AccessibilityFind(query) string`, `AccessibilityNodeAction(json)`, `AccessibilityScreenshot()` |
| Tool catalog | `Tools() string` - JSON array of `appkit.NativeTool` entries (`name`, `description`, `inputSchema`) describing the `Android.*` capability surface, ready for an external MCP server/gateway to expose |
| Special access | `HasUsageAccess() bool`, `RequestUsageAccess()`, `UsageStatsJSON(range)`, `UsageEventsJSON(range)`, `HasAllFilesAccess() bool`, `RequestAllFilesAccess()`, `CanInstallUnknownApps() bool`, `RequestInstallUnknownApps()`, `InstallAPK(path)`, `CanWriteSettings() bool`, `RequestWriteSettings()`, `SystemSettingGet(ns, key) string`, `SystemSettingSet(ns, key, value) string`, `HasNotificationPolicyAccess() bool`, `RequestNotificationPolicyAccess()`, `NotificationPolicyJSON() string`, `SetInterruptionFilter(filter int)`, `SetNotificationPolicy(json)`, `CanScheduleExactAlarms() bool`, `RequestExactAlarmAccess()` |
| Bound services | `RequestAccessibility()`, `NotificationAccessEnabled() bool`, `RequestNotificationAccess()`, `ActiveNotificationsJSON() string`, `StartVPN(json)`, `StopVPN()`, `VPNState() string`, `VPNFile() (*os.File, error)`, `DeviceAdminActive() bool`, `RequestDeviceAdmin()`, `RemoveDeviceAdmin()`, `LockNow()`, `WipeData()`, `Reboot()`, `ResetPassword(pw, flags) bool`, `SetPasswordMinimumLength(n)`, `SetPasswordQuality(q)`, `SetMaximumTimeToLock(ms)`, `SetMaximumFailedPasswordsForWipe(n)`, `HasCallScreeningRole() bool`, `RequestCallScreeningRole()`, `SetCallScreeningHandler(func(string) string)`, `HasBackgroundLocation() bool`, `RequestBackgroundLocation()`, `StartLocationUpdates(json)`, `StopLocationUpdates()`, `FCMSubscribe(topic)`, `FCMUnsubscribe(topic)`, `FCMDeleteToken()` |

appkit does not ship an MCP server or gateway: `Tools()` returns the
`NativeTool` catalog so an external process can build one.

Complex calls take JSON payloads (documented on each method); asynchronous
results are delivered to the page through the events bridge as
`common:*` events (`common:biometric`, `common:location`, `common:permission`,
`common:capture`, `common:keyboard`, `common:motion`, `common:proximity`,
`common:install`, `common:exactAlarm`,
`common:callScreeningRole`, `common:push`). See
[Permissions and Services](#permissions-and-services)
for how each capability is enabled and granted on Android.

### App events

```go
//go:build android

import "github.com/malivvan/appkit"

func watchLifecycle() {
	off := appkit.OnAppEvent(appkit.EventActivityResumed, func(data map[string]any) {
		// ...
	})
	defer off()
}
```

Event types: `EventActivityCreated`, `EventActivityStarted`,
`EventActivityResumed`, `EventActivityPaused`, `EventActivityStopped`,
`EventApplicationLowMemory`, `EventBatteryChanged`, `EventNetworkChanged`,
`EventThemeChanged`, `EventScreenLocked`, `EventScreenUnlocked`,
`EventAccessibilityEvent`, `EventAccessibilityState`, `EventVPNState`,
`EventNotificationPosted`, `EventNotificationRemoved`, `EventListenerConnected`,
`EventDeviceAdminEnabled`, `EventDeviceAdminDisabled`,
`EventDeviceAdminPassword`, `EventCallScreening`. Events are also
forwarded to the page's events bridge under their names
(`android:ActivityResumed`, `android:BatteryChanged`, ...), so JavaScript can
observe them with `events.on("android:ActivityResumed", handler)`.

### Permissions and Services

Each capability below is opt-in through a permission key in `appkit.yml`
(`appkit perm add <key>`) or, for FCM, the `push:` section. The matching
manifest entry or bound service is **only declared when its key is enabled**, so
a default APK stays free of the components Google Play Protect treats as
sensitive. Most "special app access" grants are not runtime dialogs: call the
`Request*` method to open the relevant Settings screen, then check with the
matching boolean when the app resumes.

| Capability | Permission key | Go API (`appkit.Android`) | Where the user grants it |
|---|---|---|---|
| Accessibility service | `accessibility` | `RequestAccessibility()`, `AccessibilityConnected()`, `AccessibilitySnapshot()`, `AccessibilityFind`, `AccessibilityNodeAction`, `AccessibilityScreenshot`, `PerformGlobalAction`, `DispatchGesture` | Settings > Accessibility > Appkit remote control service |
| VPN tunnel | `vpn` | `StartVPN(json)`, `StopVPN()`, `VPNState() string`, `VPNFile() (*os.File, error)` | VPN consent prompt on first `StartVPN` (Settings > VPN) |
| Notification access | `notification_access` | `NotificationAccessEnabled() bool`, `RequestNotificationAccess()`, `ActiveNotificationsJSON() string` | Settings > Notifications > Device & app notifications |
| Usage access | `usage_stats` | `HasUsageAccess() bool`, `RequestUsageAccess()`, `UsageStatsJSON(range)`, `UsageEventsJSON(range)` | Settings > Apps > Special app access > Usage access |
| All files access | `storage_all_files` | `HasAllFilesAccess() bool`, `RequestAllFilesAccess()` | Settings > Apps > Special app access > All files access |
| Install unknown apps | `install_unknown_apps` | `CanInstallUnknownApps() bool`, `RequestInstallUnknownApps()`, `InstallAPK(path)` | Settings > Apps > Special app access > Install unknown apps |
| Modify system settings | `system_settings` | `CanWriteSettings() bool`, `RequestWriteSettings()`, `SystemSettingGet(ns, key)`, `SystemSettingSet(ns, key, value)` | Settings > Apps > Special app access > Modify system settings |
| Do Not Disturb | `notification_policy` | `HasNotificationPolicyAccess() bool`, `RequestNotificationPolicyAccess()`, `NotificationPolicyJSON() string`, `SetInterruptionFilter(filter)`, `SetNotificationPolicy(json)` | Settings > Apps > Special app access > Do Not Disturb access |
| Exact alarms | `exact_alarm` (or `exact_alarm_install`) | `CanScheduleExactAlarms() bool`, `RequestExactAlarmAccess()` | Settings > Apps > Special app access > Alarms & reminders |
| Battery optimization | `battery_optimization` | `RequestIgnoreBatteryOptimization()`, `IsIgnoringBatteryOptimizations() bool` | Settings > Apps > Special app access > Battery optimization |
| Full-screen intent | `full_screen_intent` | `Notify(json)` with `"fullScreenIntent":true` | System permission (Android 14+ limits it to calling/alarm apps) |
| Device admin | `device_admin` | `DeviceAdminActive() bool`, `RequestDeviceAdmin()`, `RemoveDeviceAdmin()`, `LockNow()`, `WipeData()`, `Reboot()`, `ResetPassword(pw, flags)`, `SetPasswordMinimumLength`, `SetPasswordQuality`, `SetMaximumTimeToLock`, `SetMaximumFailedPasswordsForWipe` | Settings > Security > Device admin apps |
| Call screening | `call_screening` | `HasCallScreeningRole() bool`, `RequestCallScreeningRole()`, `SetCallScreeningHandler(func(string) string)` | Role request prompt (Settings > Default apps > Call screening) |
| Background location | `background_location` | `HasBackgroundLocation() bool`, `RequestBackgroundLocation()`, `StartLocationUpdates(json)`, `StopLocationUpdates()` | Location permission > Allow all the time (after foreground location) |
| Firebase Cloud Messaging | `push: { fcm: true }` | `PushToken() string`, `FCMSubscribe(topic)`, `FCMUnsubscribe(topic)`, `FCMDeleteToken()` | n/a (Google Play services) |

#### VPN

```go
//go:build android

// Start a tunnel; the user is asked to consent the first time.
appkit.Android.StartVPN(`{
  "name": "my-vpn",
  "addresses": ["10.0.0.2/24"],
  "routes": ["0.0.0.0/0"],
  "dns": ["1.1.1.1"],
  "mtu": 1280
}`)

// Once "android:vpnState" reports {"connected":true}, take the TUN fd and run
// your own Go packet engine on it.
f, err := appkit.Android.VPNFile()
if err == nil {
    defer f.Close()
    // read/write raw IP packets on f...
}
```

The tunnel engine is yours (for example a Go netstack); appkit provides the
thin `VpnService`, the consent flow, and the file-descriptor handoff.
`VPNState()` returns the current state JSON. The service stays alive while the
tunnel is established, so appkit posts a regular ongoing notification instead
of a foreground service (a `VpnService` has no API-34 foreground service type).

#### Accessibility

```go
appkit.Android.RequestAccessibility() // deep-link to Settings > Accessibility
```

Once the user enables the service, `AccessibilityConnected()` is true and the
existing UI-automation methods (`AccessibilitySnapshot`, `AccessibilityFind`,
`AccessibilityNodeAction`, `AccessibilityScreenshot`, `PerformGlobalAction`,
`DispatchGesture`) work. Events and connection state arrive as
`android:accessibilityEvent` / `android:accessibilityState`.

#### Notification access

```go
appkit.Android.RequestNotificationAccess()
if appkit.Android.NotificationAccessEnabled() {
    posted := appkit.Android.ActiveNotificationsJSON()
    _ = posted
}
```

Live updates arrive as `android:notificationPosted` /
`android:notificationRemoved`; connection state as
`android:notificationListenerConnected` (subscribe with
`OnAppEvent(EventNotificationPosted, ...)`, `EventNotificationRemoved`,
`EventListenerConnected`, or `events.on(...)`).

#### Usage access, all files, system settings, DND, exact alarms, unknown apps

Check with `Has*`/`Can*`, open the screen with `Request*`, then act:

```go
if !appkit.Android.HasUsageAccess() {
    appkit.Android.RequestUsageAccess()
}
stats := appkit.Android.UsageStatsJSON(`{"begin":0,"end":0,"interval":"daily"}`)

if !appkit.Android.CanWriteSettings() {
    appkit.Android.RequestWriteSettings()
}
value := appkit.Android.SystemSettingGet("system", "screen_brightness")
appkit.Android.SystemSettingSet("system", "screen_brightness", "128")

if !appkit.Android.HasNotificationPolicyAccess() {
    appkit.Android.RequestNotificationPolicyAccess()
}
policy := appkit.Android.NotificationPolicyJSON()
appkit.Android.SetInterruptionFilter(1) // e.g. PRIORITY

appkit.Android.RequestExactAlarmAccess()
canExact := appkit.Android.CanScheduleExactAlarms()
appkit.Android.InstallAPK("/data/.../update.apk")
```

Query/getter methods return JSON envelopes (`{"ok":true,...}` or
`{"ok":false,"error":"..."}`); `ok` is false when the permission or target is
missing. `MANAGE_EXTERNAL_STORAGE`, `REQUEST_INSTALL_PACKAGES`,
`REQUEST_IGNORE_BATTERY_OPTIMIZATIONS`, `USE_EXACT_ALARM` and device admin are
subject to Google Play policy review — only enable them when your app's core
function justifies them.

#### Device admin

```go
if !appkit.Android.DeviceAdminActive() {
    appkit.Android.RequestDeviceAdmin()
}
// After the user activates the admin:
appkit.Android.LockNow()
appkit.Android.SetPasswordMinimumLength(6)
```

`LockNow`, `WipeData`, `Reboot` and `ResetPassword` require an active admin;
`WipeData` is irreversible. Lifecycle events: `android:deviceAdminEnabled`,
`android:deviceAdminDisabled`, `android:deviceAdminPasswordChanged`.

#### Call screening

Call screening uses the `ROLE_CALL_SCREENING` role (the
`BIND_SCREENING_SERVICE` permission is signature/privileged):

```go
if !appkit.Android.HasCallScreeningRole() {
    appkit.Android.RequestCallScreeningRole()
}
appkit.Android.SetCallScreeningHandler(func(detailsJSON string) string {
    // Inspect the call details JSON; decide quickly on the binder thread.
    return `{"action":"allow"}` // allow | reject | silence | block
})
```

Each incoming call is also reported as `android:callScreening`.

#### Background location

`ACCESS_BACKGROUND_LOCATION` must be requested after foreground location is
granted; on Android 14+ background streaming runs in a `location`-typed
foreground service with an ongoing notification:

```go
if !appkit.Android.HasBackgroundLocation() {
    appkit.Android.RequestBackgroundLocation()
}
appkit.Android.StartLocationUpdates(`{"minTimeMs":5000,"minDistanceM":0}`)
// updates arrive as common:location with {"background":true,...}
appkit.Android.StopLocationUpdates()
```

#### Full-screen intent

Pass `fullScreenIntent` (and optionally `category`/`priority`) in the `Notify`
payload; the `full_screen_intent` key declares `USE_FULL_SCREEN_INTENT`:

```go
appkit.Android.Notify(`{"title":"Incoming call","body":"Ada","fullScreenIntent":true,"category":"call","priority":"high"}`)
```

On Android 14+ the system only permits full-screen intents for calling/alarm
apps (`NotificationManager.canUseFullScreenIntent()`); appkit falls back to a
high-priority heads-up notification when not permitted.

#### Firebase Cloud Messaging

Add the `push:` section to `appkit.yml` and place `google-services.json` in your
module directory:

```yaml
push:
  fcm: true
```

```go
token := appkit.Android.PushToken() // "" until the first token arrives
appkit.Android.FCMSubscribe("news")
appkit.Android.FCMUnsubscribe("news")
appkit.Android.FCMDeleteToken()
```

`common:push` events carry tokens and messages —
`{"type":"token","token":"..."}`,
`{"type":"message","id":...,"from":...,"data":{...},"notification":{...}}`,
topic results `{"type":"topic","op":"subscribe","topic":"news","ok":true}`, and
token deletion `{"type":"tokenDeleted","ok":true}`. Notification-block messages
are posted automatically; data-only messages are forwarded to Go/JS for
handling; taps arrive as `app:newIntent`. `AppkitPushService` is only declared
when `push.fcm` is true.

**Server-side sending** lives in the standalone `fcm` module
(`github.com/malivvan/appkit/fcm`), kept out of the library module so the
library avoids `net/http`. It wraps the official FCM HTTP v1 client:

```go
import "github.com/malivvan/appkit/fcm"

client, err := fcm.NewClient(ctx, "my-firebase-project", serviceAccountJSON)
name, err := client.Send(ctx, fcm.Message{
    Token: token, Title: "Build finished", Body: "All tests passed",
    Data: map[string]string{"build": "123"},
})
```

### Build tool and CLI

The build/packaging CLI is the separate Go module at **`./cmd`**
(`github.com/malivvan/appkit/cmd`, with a `replace` to `..`), so packaging
dependencies (nFPM, winres, ...) never leak into the appkit library. It requires
Go 1.27.4+. Build it once:

```sh
cd cmd
go build -o ../appkit .
cd ..
```

It reads `appkit.yml` by searching upward from the current directory, or from
the global `--config path` flag.

```sh
# Create a project (appkit.yml + main.go + frontend/index.html)
./appkit init --scaffold --name "My App" --app-id com.example.myapp

# Install/repair the Android toolchain into ~/.appkit
./appkit doctor --fix --yes

# Choose Android permissions
./appkit perm add camera location
./appkit perm add --preset remote_control

# Build a debug APK -> bin/<name>.apk
./appkit build
./appkit build --production          # release APK (keystore via env/config)
./appkit build --fat                 # arm64-v8a + x86_64
./appkit build --generate-only       # only sync the Gradle/Java scaffold
./appkit build --compile-only        # compile libappkit.so, skip Gradle

# Device workflows
./appkit run                          # build, install, launch on a device
./appkit dev                          # build -> install -> launch -> logs -> watch
./appkit dev --watch=false --logs=false
./appkit device                       # list adb devices
./appkit logs                         # filtered logcat (--all for everything)
./appkit clean                        # bin/ + scaffold intermediates (keeps scaffold/cache)

# Desktop and Android release packages
./appkit pack --format all --output dist

# Sign desktop releases for auto-update (see Auto-update below)
./appkit update keygen --out update-key.hex
./appkit update sign --file dist/myapp_linux_amd64
```

| Command | Purpose / notable flags |
|---|---|
| `init` | Write `appkit.yml`; `--name`, `--app-id`, `--scaffold` (also writes `main.go` + `frontend/index.html`), `--force`. |
| `perm list\|add\|remove\|preset` | Manage permission keys in `appkit.yml`; `add` accepts `--preset NAME`. |
| `build` | Sync scaffold, compile Go with the NDK, assemble APK; `--production`, `--abi`, `--fat`, `--generate-only`, `--compile-only`. |
| `run` | Build debug APK, install and launch; `--device serial`. |
| `dev` | Run + stream logs + rebuild/reinstall on file changes; `--device`, `--watch`, `--logs`, `--abi`. |
| `device [list]` | List devices reported by `adb`. |
| `logs` | Stream logcat; `--all` disables the appkit/AndroidRuntime filter. |
| `clean` | Remove `bin/`, legacy `build/android`, and Gradle intermediates in the scaffold. |
| `doctor` | Check/fix Go, JDK 17+, SDK, NDK, adb, emulator, udev rules; `--fix`, `--yes`, `--json`, `--udev`, `--compile-sdk`, `--ndk-version`. |
| `pack` | Build release packages; see [Release packages](#release-packages). |
| `update keygen\|public\|sign\|verify\|sign-dir` | Ed25519 keys and release signing for auto-update; see [Auto-update](#auto-update). |
| `version` | Print the CLI version. |

Shell completion is available via `appkit completion bash|zsh|fish|powershell`.
Every command supports `--help`.

### Configuration reference

`appkit.yml` holds the Android target, Go build settings, and optional `package:`
section. Defaults shown; `appkit init` writes a documented starter file.

```yaml
app_id: com.example.myapp          # reverse-DNS application id
name: My App
version: 1.0.0
version_code: 1

min_sdk: 24
target_sdk: 34
compile_sdk: 35

abis: [arm64-v8a]                  # arm64-v8a, armeabi-v7a, x86_64, x86
permissions: []                    # canonical keys, see `appkit perm list`

go:
  tags: [android]
  ldflags: ""                      # default "-s -w -buildid="
  dir: "."                         # directory of the main package

build:
  output_dir: bin

keystore:                          # optional; env vars take precedence
  file: release.jks

push:                              # opt-in Firebase Cloud Messaging
  fcm: false                       # adds firebase-messaging + AppkitPushService

update:                            # opt-in auto-update (ed25519-signed GitHub Releases)
  public_key: ""                   # 64-hex ed25519 public key from `appkit update keygen`
  repo: ""                         # owner/repo for GitHub Releases
  channel: stable                  # stable or beta (include prereleases)
  asset: ""                        # optional asset-name pattern: {name}_{goos}_{goarch}

package:                           # used by `appkit pack` (optional)
  name: my-app
  maintainer: "Me <me@example.com>"
  description: "My app"
  homepage: "https://example.com"
  license: "MIT"
  binary: my-app
  backend: gtk4                    # gtk3 or gtk4 (Linux runtime deps)
  architectures: [amd64, arm64]    # default GOARCH list for pack
  formats: [android, deb, rpm, apk, ipk, arch, msi, darwin]
  depends: []                      # extra runtime dependencies for Linux packages
  icon: icon.png                   # PNG icon; defaults to appkit's built-in icon
  desktop: true                    # .desktop / Windows shortcuts / macOS .app
```

### Permissions and signing

Android permissions are data, not hard-coded manifest edits. `appkit perm list`
prints the catalog (`camera`, `location`, `microphone`, `contacts`, `storage`,
`storage_all_files`, `notifications`, `accessibility`, `vpn`,
`notification_access`, `usage_stats`, `install_unknown_apps`, `system_settings`,
`notification_policy`, `exact_alarm`, `exact_alarm_install`,
`full_screen_intent`, `device_admin`, `call_screening`, `background_location`,
`battery_optimization`, `foreground_service`, `boot`, `overlay`, `bluetooth`,
`biometric`, ...) and the named presets (`keepalive`, `remote_control`). The
harmless defaults (`internet`, `network_state`, `wifi_state`, `vibrate`,
`wake_lock`) are always emitted.

The same catalog is available from Go through `appkit.Permissions`, a slice of
canonical permission keys, so tools and apps can validate, expand or render
permissions without shelling out to the CLI:

```go
perms := appkit.Permissions{"camera", "location"}
xml, err := perms.UseXML()        // <uses-permission> manifest block
// unknown keys are an error; UseFeaturesXML() returns optional hardware features.
if perms.Has("camera") { /* ... */ }
perms, err = perms.Add("vpn")
perms = perms.Remove("camera")
normalized, err := perms.Normalize() // trim, de-duplicate and validate

catalog := perms.Catalog()           // []appkit.Permission, sorted by key
presets := perms.Presets()           // []appkit.PermissionPreset
defaults := perms.Defaults()         // always-enabled keys
keys, err := perms.ExpandPreset("keepalive")
```

`Permission` describes one catalog key (`Key`, `Manifest`, `Entries
[]PermissionEntry`, `Protection PermissionProtection`, `Runtime`, `Feature`,
`Notes`); `PermissionPreset` holds a named bundle of keys (`Name`,
`Description`, `Keys`); the `PermissionNormal`, `PermissionDangerous`,
`PermissionSignature` and `PermissionSpecial` constants name the Android
protection levels. `Expand`, `UseXML` and `UseFeaturesXML` always include the
defaults and de-duplicate manifest entries.

Sensitive manifest components are **permission-gated**: the accessibility
service (`accessibility`), VPN service (`vpn`), notification listener
(`notification_access`), device admin receiver (`device_admin`), call screening
service (`call_screening`), background location service
(`background_location`), keep-alive foreground service (`foreground_service`),
boot receiver (`boot`), push service (`push.fcm`), and library-injected
permissions such as `USE_BIOMETRIC` are only declared when their key is
enabled. A default `appkit init` + `appkit build` APK therefore avoids the
sensitive components that trigger Google Play Protect's sideload block. See
[Permissions and Services](#permissions-and-services)
for the runtime check/request APIs and where the user grants each one.

Release APKs read the keystore from environment variables (which override the
`keystore.file` config):

```sh
export APPKIT_KEYSTORE_FILE=/path/to/release.jks
export APPKIT_KEYSTORE_PASSWORD=...
export APPKIT_KEY_ALIAS=...
export APPKIT_KEY_PASSWORD=...
```

Without them a release build falls back to the debug keystore (suitable for
testing, not distribution).

### Toolchain and scaffold layout

Everything appkit generates for Android lives in **`~/.appkit`** (override with
`APPKIT_HOME`):

```
~/.appkit/env                                    shell environment (ANDROID_HOME, NDK, PATH)
~/.appkit/sdk/                                   managed Android SDK + NDK
~/.appkit/projects/<project>-<hash>/             persistent Gradle/Java scaffold per project
~/.appkit/projects/<project>-<hash>/gradle-home/ per-project Gradle cache (GRADLE_USER_HOME)
```

`appkit doctor --fix --yes` installs missing packages on CachyOS/Arch (pacman)
and Ubuntu/Debian (apt), installs the Android SDK/NDK into `~/.appkit/sdk`, and
writes `~/.appkit/env` for your shell. It checks Go, JDK 17+, command-line
tools, platform/build-tools, NDK, adb, emulator and connected devices; `--udev`
installs USB device rules. The scaffold for a project is keyed by its canonical
root path and re-synced with the current `appkit.yml` and the embedded
Gradle/Java template before every generate/compile/assemble step, so config
changes and appkit updates always reach the next build. Only changed template
files are rewritten (keeping Gradle incremental), and files removed from the
template are pruned. Your repository carries only `appkit.yml`, Go sources and
web assets - never Java or Gradle files.

Gradle caching is per project: the wrapper distribution, dependency cache and
local build cache (`org.gradle.caching=true`) live in the scaffold's
`gradle-home/`, passed as `GRADLE_USER_HOME` (an explicitly set
`GRADLE_USER_HOME` in your environment is still respected). `appkit clean`
removes `bin/`, any legacy project-local `build/android`, and Gradle
intermediates while keeping the scaffold sources and the Gradle cache.

### Release packages

`appkit pack` compiles the desktop app and builds release packages. Formats are
comma-separated with `--format`:

| Format | Platform | Tool | Artifact |
|---|---|---|---|
| `android` | Android APK (release by default) | NDK + Gradle | `bin/<app>.apk` |
| `deb` | Debian / Ubuntu | nFPM | `.deb` |
| `rpm` | Fedora / RHEL | nFPM | `.rpm` |
| `apk` | Alpine | nFPM | `.apk` |
| `ipk` | opkg targets | nFPM | `.ipk` |
| `arch` (`archlinux`, `pacman`) | Arch Linux | nFPM | `.pkg.tar.zst` |
| `msi` (`windows`) | Windows installer | nFPM + winres | `.msi` |
| `darwin` (`macos`, `osx`) | macOS universal | pure-Go fat Mach-O + `.icns` | `_darwin_universal` + `.app` |

`--format linux` selects the five Linux formats; `--format all` selects Android
plus all Linux, Windows and macOS targets. When `--format` is omitted the
`package.formats` list from `appkit.yml` is used, falling back to `android`.

Pack flags: `--format`, `--backend gtk3|gtk4` (Linux runtime dependencies),
`--arch amd64,arm64` (default `package.architectures` or host `GOARCH`),
`--output DIR` (default `build.output_dir`), `--depends` (extra runtime deps),
`--no-desktop` (skip `.desktop`, Windows shortcuts and the `.app` bundle), plus
the Android build flags (`--production`, `--abi`, `--fat`, `--generate-only`,
`--compile-only`). macOS always builds a universal `amd64`+`arm64` executable
regardless of `--arch`.

Linux runtime dependencies are selected per format and GTK backend (glib,
gdk-pixbuf, libX11 and gio are transitive dependencies):

| Format | gtk3 | gtk4 |
|---|---|---|
| deb | `libgtk-3-0t64 \| libgtk-3-0`, `libwebkit2gtk-4.1-0 \| libwebkit2gtk-4.0-37` | `libgtk-4-1`, `libwebkitgtk-6.0-4` |
| rpm | `gtk3`, `webkit2gtk4.1` | `gtk4`, `webkitgtk6.0` |
| apk (Alpine) | `gtk+3.0`, `webkit2gtk-4.1` | `gtk4.0`, `webkit2gtk-6.0` |
| arch | `gtk3`, `webkit2gtk-4.1` | `gtk4`, `webkitgtk-6.0` |
| ipk | none by default | none by default |

openSUSE uses different RPM names (`libgtk-3-0`, `libwebkit2gtk-4_1-0`,
`libgtk-4-1`, `libwebkitgtk-6_0-4`) and opkg targets vary - add or override
with `package.depends` / `--depends`. The Windows MSI installs under
`Program Files/<name>/`, embeds the icon, manifest and version info into the
`.exe`, and (unless `--no-desktop`) creates Start Menu and Desktop shortcuts.
The macOS output is a universal Mach-O executable plus a
`<Display Name>.app` bundle with `Info.plist` and `.icns`.

`package.icon` (PNG) is applied on every target: Linux hicolor icons
(16–256 px) and the `.desktop` entry, the Windows `.exe` resource and MSI
shortcut icon, the macOS `.icns`, and the Android launcher mipmaps
(`ic_launcher.png` / `ic_launcher_round.png`, 48–192 px). When unset, appkit's
built-in icon is used everywhere.

On tagged releases (`v*`), CI publishes the cross-compiled CLI binaries from
`./cmd` as `appkit_<os>_<arch>` (with the tag injected as the CLI version), the
desktop demo binaries from `./demo` as `appkit_demo_<os>_<arch>`, the demo's
Android APK and desktop packages (deb/rpm/apk/ipk/arch/MSI/macOS archive), and a
`SHA256SUMS` file.

## Demo and testing

`./demo` is the single showcase app for every platform - desktop and Android -
carrying `demo/appkit.yml` with Android and packaging settings. The same page
runs on desktop (custom frameless chrome, drag regions, bindings, events,
dialogs, clipboard, notifications, tray, autostart, Open/Reveal, security) and
on Android (responsive touch layout, safe-area insets, Mobile section wired to
`appkit.Android.*`; desktop-only sections hide themselves).

```sh
go run ./demo             # desktop showcase (custom chrome, all features)
go run ./demo -frame      # showcase with the OS window frame
go run ./demo -http       # UI over loopback http://localhost (App.HTTP)
go run ./demo -tray       # showcase + tray menu
go run ./demo -selftest   # automated desktop self test, exits 0/1
```

Android demo build/packages:

```sh
cd cmd && go build -o ../appkit . && cd ..
./appkit --config demo/appkit.yml doctor --fix --yes
./appkit --config demo/appkit.yml build      # -> demo/bin/appkit-demo.apk
./appkit --config demo/appkit.yml pack       # Android APK + desktop packages
```

`./demo --selftest` covers bridge echo, a bridge-burst performance smoke check,
all binding forms, events round trip, clipboard, autostart, drag regions, stable
ids, the SharedArrayBuffer context, and the maximize toggle; on Android it skips
desktop-only checks and exercises the Mobile/Android bridge section.

Testing:

```sh
go test ./...             # unit + GUI smoke tests (GUI tests self-skip headless)
go test -short ./...      # headless-only (skips GUI scenarios)
xvfb-run -a go test ./... # Linux GUI tests under Xvfb
go test -race ./...       # race detector
make bench                # headless Go IPC benchmarks (smoke: -benchtime=1x)
go test -run TestBridgeJSMicroBench -v .  # Node bridge micro-benchmark (needs node)
```

Standalone subpackage demos live in `systray/demo`, `notify/demo`, and
`dialog/demo`. `make all` runs build, vet, tests, the import check, the
cross-build matrix, the Android tooling build, the `cmd` module checks, and the
JS-parsing check (requires Node). Other useful targets: `make test-short`,
`make cross`, `make cross-bsd`, `make cross-android`, `make demo-apk`,
`make demo-pack`, `make bench`, `make cmd-build`, `make cmd-vet`,
`make cmd-test`, `make fcm-build`, `make fcm-test`, `make update-build`,
`make update-test`. See [Benchmarks and measurement](#benchmarks-and-measurement)
for the manual startup and memory procedures.

CI runs gofmt + golangci-lint across darwin/linux/windows, import restrictions,
the Android tooling build, the `cmd` module checks, unit tests with `-race`
(coverage is uploaded to Codecov), Linux GTK3/GTK4 tests under Xvfb and
headless, macOS tests, Windows WebView2 tests, FreeBSD/NetBSD cross-builds and
lint, the full binary/packaging matrix, and publishes a GitHub release for
`v*` tags.

## Benchmarks and measurement

CI runs the headless unit/JS benchmarks; first-paint timing and memory are
platform measurements. These procedures check that startup stays dominated by
the platform WebView spawn (the floor) and not by Go-side work, and that memory
scales only with resident WebViews.

### Startup measurement (manual procedure)

**What is already deferred**

- `App.begin()` no longer loads the engine. `ensureInit()` runs on the first
  `App.Show` (via `App.start`), so `Copy`, `Paste`, `Notify`, `Open` and
  `Reveal` do not pay the GTK/WebKit (or Cocoa/WebKit) dlopen cost.
- `App.start` no longer decodes the app icon or scales the tray icon. Both run
  on a background goroutine after the first view is wired (`startIcons`), with
  the native `setAppIcon` call dispatched to the view's UI loop.
- `App.Wait` only wakes the UI loop when it is actually pumping.

**Procedure**

Instrument the three phases in a scratch copy of `demo/main.go` (or a minimal
app) with `time.Now()` timestamps:

1. `t0`: process start (first line of `main`).
2. `t1`: immediately before `app.Show(view)` (covers runtime setup).
3. `t2`: immediately after `app.Show(view)` returns (covers `ensureInit`,
   `newView`, WebView/window creation, binding install, `Navigate`).
4. `t3`: inside `view.Ready` (first page load complete → first meaningful paint
   is at or before this point).
5. `t4`: first bound function response (sanity check of the bridge round trip).

Report `t1-t0`, `t2-t1`, `t3-t2`, and `t3-t0`. `t3-t2` is dominated by the
platform WebView process spawn (WebProcess fork, GPU negotiation, sandbox /
compositor init - typically ~100-200 ms on macOS and Linux GTK). `t1-t0` and
the Go part of `t2-t1` should be sub-millisecond; if they grow, treat it as a
regression.

Run on each desktop platform in release mode (`-ldflags="-s -w"`); Android
startup timing needs `adb shell am start -W` plus logcat timestamps.

### Baseline: Go-side IPC benchmarks

Measured on Linux/amd64 (i5-8250U, Go 1.27.5) with
`go test -short -run '^$' -bench . -benchtime=200ms -benchmem .`:

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| `BenchmarkWrapBindingCall` | 3070 | 208 | 10 |
| `BenchmarkCallBindingReplyScript` | 5873 | 793 | 26 |
| `BenchmarkWorkQueueDrain` (64 tasks) | 5324 | 2310 | 11 |
| `BenchmarkReplyQueueBatch` (32 replies) | 3225 | 5360 | 8 |
| `BenchmarkContentServe/html` | 1421 | 368 | 9 |
| `BenchmarkContentServe/css` | 1003 | 320 | 6 |

Node bridge micro-benchmark (`go test -run TestBridgeJSMicroBench -v .`):
`call` ≈ 14 µs/op and `onReply` ≈ 0.5 µs/op (call includes
`crypto.getRandomValues` plus `JSON.stringify`; reply uses the raw-JSON fast
path, no `JSON.parse`).

### Memory measurement (manual procedure)

Memory in a WebView app is dominated by the platform WebView processes and
scales with the number of resident WebViews, not with idle time. Use this
procedure for release checks and after changing window lifecycle handling.

**What appkit configures now**

- **Window lifecycle**: `View.Close()` destroys the WebView (reclaiming its
  renderer and GPU memory); `View.Hide()` keeps it alive. Use `Close()` for
  infrequently used windows (see the
  [window lifecycle policy](#window-lifecycle-and-memory)).
- **WebKitGTK cache model**: `WEBKIT_CACHE_MODEL_DOCUMENT_VIEWER` is set on the
  WebKit context (smaller cache; appkit apps are not browsers).
- **WebKitGTK memory pressure**: a `WebKitMemoryPressureSettings` object limits
  the web process to 512 MB with a 0.5 kill threshold (when WebKitGTK ≥ 2.34
  exposes the API), so a runaway page is killed instead of driving the host to
  OOM.
- **WebView2**: no suspend/restore policy is applied by default (deferred; the
  interface is runtime-dependent).
- **Android**: `setRendererPriorityPolicy(RENDERER_PRIORITY_BOUND, true)` and
  `onRenderProcessGone` recreate the activity if the system reclaims a hidden
  renderer; `android:hardwareAccelerated="true"` and a high render priority are
  set.

**Procedure**

1. Launch the app with a **fixed number of windows** (for example one main
   window; then open a second window, then close it).
2. Sample private memory every 30 s for 30+ minutes (CI cannot do this
   reliably, so run locally/release-time) by role:
   - **Linux/BSD**: `ps -o pid,rss,comm -C WebKitWebProcess,WebKitNetworkProcess`
     plus the main process and the compositor if separate.
   - **macOS**: Activity Monitor / `ps` for the app, `com.apple.WebKit.WebContent`
     (one per WKWebView), `com.apple.WebKit.GPU`, `com.apple.WebKit.Networking`.
   - **Windows**: Task Manager / `Get-Counter` for the app and the
     `msedgewebview2.exe` browser/renderer/GPU/utility processes.
   - **Android**: `adb shell dumpsys meminfo <package>` (PSS per process).
3. Pass conditions:
   - Memory is flat over time at a fixed window count (no idle leak).
   - Closing a cold window with `Close()` returns its renderer/GPU memory to
     baseline; `Hide()` is expected to return nothing (it keeps the WebView).
   - No unbounded `WebKitWebProcess` growth: check for root-level
     `backdrop-filter`, per-element `will-change`, or `translateZ(0)` layers
     (the known compositor-layer leak trigger), and confirm the memory-pressure
     limit is active if a page does over-allocate.
4. Record the numbers (date, platform, WebView version, window count) in the
   release notes or a local note.

**Baseline approach**

Compare windows with the same WebView count across builds; a regression is a
higher per-window increment or a non-flat curve over the soak window. The
WebKitGTK web-process cap and cache model should keep idle Linux memory below
the pre-optimization default (`WEB_BROWSER` cache model, no pressure limit).

## Troubleshooting

- **`none of [libgtk-3.so.0 …] could be loaded`** - install a WebKitGTK
  runtime (see [Installation](#installation)) and confirm it is on the loader
  path: `ldconfig -p | grep -E 'gtk|webkit'`.
- **Black/blank window on Linux** - another GTK stack may be loaded, or a
  matching `libepoxy`/GPU driver is missing; pin a backend with
  `APPKIT_BACKEND=webkit2gtk-4.1` or `APPKIT_BACKEND=webkitgtk-6.0`, or run
  under `xvfb-run -a` to isolate display issues.
- **No window on a headless box** - there is no display; run under
  `xvfb-run -a`.
- **Buttons in the title bar do not click** - the drag region swallows clicks;
  add `-app-region: no-drag` to interactive children.
- **CSP blocks a resource or script** - adjust `App.Security.CSP` (or `DevCSP`
  for debug builds) and watch the web console; on Linux appkit's CSP is a
  document-start meta policy (see [Security](#security)).
- **Windows: WebView2 missing** - install the Evergreen WebView2 Runtime; the
  app returns a clear error instead of crashing. Use `WEBVIEW2_DEBUG=1` for
  engine diagnostics.
- **macOS notifications do nothing** - UserNotifications require a bundled
  `.app` the user granted permission; otherwise `ErrUnavailable` is returned.
- **`systray.ErrUnsupported` from menus** - Linux/BSD/Android have no
  cross-desktop application menu bar or standalone pop-up context menu; use the
  native tray menu (`systray.Set`/`Run`) plus an in-page menu there. On Windows
  use `systray.AttachMenu` (with `View.Window`) instead of `SetMenu`.
- **`appkit.Android` undefined on desktop** - the Android API only compiles for
  `GOOS=android`; guard it in a `//go:build android` file (see
  `demo/platform_android.go`).
- **Android toolchain issues** - run `appkit doctor` (or `doctor --fix --yes`);
  the managed SDK/NDK live in `~/.appkit/sdk`.
- **Animations/transitions feel slow on Linux** - the compositor may be on the
  CPU. Do not set `WEBKIT_DISABLE_DMABUF_RENDERER=1` or
  `WEBKIT_DISABLE_COMPOSITING_MODE=1` as a blanket fix (they collapse the
  composite phase); on NVIDIA appkit sets `__NV_DISABLE_EXPLICIT_SYNC=1`
  automatically (force a profile with `APPKIT_GPU_PROFILE`). If only the
  composite phase is slow while scroll/repaint are fine, suspect the compositor
  rather than page JavaScript.
- **Memory grows with open windows** - memory tracks the resident WebView count.
  `Close()` cold windows instead of `Hide()`-ing them, prefer one window with
  SPA routes, and avoid root-level `backdrop-filter` or permanent per-element
  `will-change` / `translateZ(0)` layers.

## Contributing

Read [AGENTS.md](AGENTS.md) first - it is the repository contract (no cgo except
the Android JNI bridge, runtime-loaded platform libraries via purego,
kind-dispatched bindings with no reflection walking, declarative `App`/`View`
settings, and the build matrix that must stay green). Before submitting run:

```sh
gofmt -l .
go vet ./...
go test -short ./... && go test ./...
go test -run 'Script|Bridge' -count=1 .
make check-imports
make cross cross-bsd cross-android
make cmd-build cmd-vet cmd-test
```

Java files live only in `android/template/` (the embedded Android host
template); desktop changes belong in the root `app_*`, `lib_*`, `bind_*`,
`view_*` files, and companion packages live under `dialog/`, `notify/`, `systray/`
(tray icon, native menus, context menus).

## Platform scope

appkit targets desktop platforms (Linux/BSD, macOS, Windows) and Android.
**iOS is not supported and there are no plans to add iOS support.**

## License

[MIT](LICENSE)
