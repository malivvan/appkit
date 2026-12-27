# PLAN.md — Desktop features: auto-update, global shortcuts, native menus, multi-window

> **Audience.** This plan is written to be executed by an AI coding agent
> (deepseek-flash under Reasonix) with no prior context on this repository.
> Everything it needs — exact file paths, exact existing symbols, the
> established patterns, and concrete steps — is spelled out below. Read the
> whole document before writing code.
>
> **Goal.** Add four desktop capabilities, reviewing each against the current
> codebase and closing every gap:
>
> 1. **Auto-update** — a self-built updater (ed25519-signed binaries served from
>    GitHub Releases), a `cmd` signing helper, and an `appkit.yml` `update:`
>    section holding the public key.
> 2. **Global shortcuts** — system-wide hotkeys, **ported in purego** (no new
>    dependency; `golang.design/x/hotkey` is used only as the API-shape
>    reference).
> 3. **Native application menus** — macOS `NSMenu` and Windows Win32 menus,
>    **ported in purego** (`glaze/menu` as reference only); Linux returns
>    `ErrUnsupported` (tray menus + in-web UI remain the Linux path).
> 4. **Multi-window** — already supported on desktop; this plan reviews it and
>    closes the remaining gaps (mostly documentation + a smoke test).
>
> **Dependency policy.** Zero new dependencies in the library module. The only
> dependency-bearing artifact is the auto-update module, which (like `fcm/`) is
> its own nested Go module so the library's `net/http`/`crypto/tls` ban is
> preserved. Everything else is purego or stdlib.

---

## Progress

- [x] **Phase 0 — Config + CLI signing**: `UpdateConfig` in `android/config.go`,
      `cmd/cmd_update.go` (`keygen/public/sign/verify/sign-dir`), tests.
- [x] **Phase 1 — Updater module (`update/`)**: semver, verify, GitHub source,
      atomic replace/rollback, manager API, tests, Makefile targets.
- [x] **Phase 2 — Global shortcuts (`shortcut/`)**: purego port (macOS Carbon,
      Windows RegisterHotKey, Linux/X11 XGrabKey, ErrUnsupported elsewhere) + tests.
- [x] **Phase 3 — Native menus (`menu/`)**: purego port (macOS NSMenu, Windows
      Win32 menu, ErrUnsupported elsewhere) + tests.
- [x] **Phase 4 — Multi-window**: reviewed (already supported per-window on all
      desktop backends), added a demo selftest + secondary view, README docs.
- [x] **Phase 5 — README + Makefile + final verification**: Auto-update /
      shortcuts / menus / multi-window docs, config reference, CLI table,
      Makefile targets, full verification.
- [x] **Final review**: verify against plan, fix gaps/bugs, final commit.

### Review notes (found and fixed during final review)

- **menu (Windows)**: `Attach` on a window that already has a menu installed now
  keeps the original window proc instead of subclassing a second time (which
  would recurse when forwarding `WM_COMMAND`) and destroys the previous `HMENU`.
- **menu (macOS)**: read `NSMenuItem.tag` with `int` width (NSInteger) rather
  than `int32`; restored the `menuSel` helper (and read the tag before dispatch).
- **menu test**: replaced `unsafe.Pointer(uintptr(1))` with a real pointer so
  `go vet` is clean.
- **shortcut (Windows)**: dropped an unused channel.
- **README Contents**: added the four new Desktop services entries.
- **Android demo build note**: the demo's desktop/Android build tags are
  pre-existing; `make cross-android` (`./...`) still passes.

**Verification run:** `gofmt -l .`, `go vet ./...` (and darwin/windows for
`menu/`+`shortcut/`), `go test -short ./...`, `go test -race ./menu/ ./shortcut/
./android/` (+ `update/`), `go test -run 'Script|Bridge' -count=1 .`, `make bench`,
`make check-imports`, `make cross cross-bsd`, `make cross-android`,
`make cmd-build cmd-vet cmd-test`, `make update-build update-test`, and the
`fcm/` tests all pass. The only failing test in this environment is the
pre-existing desktop GTK `TestCreationTimeGeometry` (no display/window manager
here), unrelated to these changes.

---

## 1. How the desktop side works (read first)

### 1.1 Repository layout that matters here

- `app_core.go` — `App` (declarative config + lazily-created `appRuntime`),
  `App.Show/Wait/Quit/Open/Reveal/Notify/Copy/Paste/Autostart`, the view
  registry (`appRuntime.views map[*View]bool`), and `ErrUnsupported`.
- `view_core.go` — `View` (window), `App.Show` (multi-view), `View.Dialog`,
  the shared `webview` handle interface.
- `app_autostart.go` — the canonical example of a **platform service**: a small
  public type (`Autostart`) wrapping a per-platform `autostartDriver`
  interface, with `Enable/Disable/Status` dispatched by `newAutostartDriver`
  (one impl per `app_{darwin,unix,windows}.go`).
- `lib_darwin.go` — macOS engine: Objective-C via `github.com/malivvan/purego/objc`
  + `purego` (no cgo). `selectorCache sync.Map` caches selectors.
- `lib_windows.go` — Windows engine: Win32/COM via `purego` + `syscall`
  (`golang.org/x/sys/windows` is already a dependency).
- `lib_unix.go` — Linux/BSD engine: GTK via `purego` dlopen.
- `app_loopback.go` — proof the repo avoids `net/http`: it hand-rolls a minimal
  HTTP/1.x server over raw `net` sockets (GET/HEAD + bounded header parse).
- `tray/`, `notify/`, `dialog/` — companion packages; each has `*.go` (shared
  API) + `*_darwin.go` / `*_windows.go` / `*_unix.go` / `*_other.go` per-platform
  impls + a `demo/`. **New `menu/` and `shortcut/` packages must copy this shape.**
- `fcm/` — the precedent for a **nested Go module**: it needs `net/http`, so it
  is its own module (`fcm/go.mod`) and is exempt from `make check-imports`.
- `android/config.go` — the shared `appkit.yml` model (`Config`, `PackageConfig`,
  `GoConfig`, `BuildConfig`, `PushConfig`, `Keystore`, `Parse`/`Marshal`/
  `Validate`/`Load`/`Save`). The desktop `package:` section already drives `pack`.
- `cmd/` — the build/packaging CLI (its own module, `cmd/go.mod`): `init`, `perm`,
  `build`, `pack`, `run`, `dev`, `device`, `logs`, `clean`, `doctor`, `version`.
  `cmd/pack_nfpm.go` holds `buildDesktopBinary` (CGO_ENABLED=0, `-ldflags`).
- `Makefile` — `check-imports` loops over `.` and `cmd` and forbids **direct**
  `net/http` and `crypto/tls` imports; `fcm-build`/`fcm-test` targets exist.

### 1.2 Hard rules that shape this plan (AGENTS.md)

1. **No cgo except the Android JNI bridge.** All desktop interaction goes through
   `purego`; every desktop GOOS/GOARCH must cross-build with `CGO_ENABLED=0`.
2. Root `*.go` files are prefixed `app_`/`lib_`/`bind_`/`view_`; subpackages
   (`tray/`, `notify/`, `dialog/`, and now `menu/`, `shortcut/`) are exempt.
3. The build matrix (`make cross`, `make cross-bsd`, `make cmd-build`,
   `make check-imports`) must stay green.
4. **Error philosophy.** Unsupported platforms return `ErrUnsupported`
   (never a half-working shim); real failures return wrapped errors.
5. Companion packages live in subpackages, not the core.

### 1.3 Key existing facts (verified)

- **Multi-window already works on desktop.** `App.Show(view)` creates a new
  `webview` per call; `appRuntime.views` registers them; `App` keeps a live
  `map[*View]bool`; `windows int32` + `Exit` drive quit-on-last-close.
  `ErrMultipleViews` is returned **only** by the Android backend.
- **`golang.design/x/hotkey` uses cgo** on macOS (`hotkey_darwin.m`, Objective-C)
  and Linux (`hotkey_x11.c`, C), and pure-Go Win32 on Windows. Because of rule 1
  we **port** it (decision confirmed with the user), not depend on it.
- **`glaze/menu` is purego** and only implements macOS `NSMenu` + Windows Win32
  menus (Linux `ErrUnsupported`). We port its mechanism.
- **`go-selfupdate`** does GitHub/Gitea/GitLab discovery + semver + SHA256/ECDSA
  verify + rollback; **`minio/selfupdate`** does the low-level binary
  replacement. We port the mechanics we need (semver compare, ed25519 verify,
  atomic replace, rollback), not their HTTP clients.
- **`crypto/ed25519`, `crypto/rand`, `crypto/sha256` are stdlib and are NOT
  forbidden** by `check-imports` (only `net/http` and `crypto/tls` are). This is
  what makes in-tree signing/verification possible.
- **`net/http` and `crypto/tls` are forbidden as direct imports in `.` and
  `cmd`**, and there is no TLS client anywhere in the repo. Therefore the
  updater's GitHub (HTTPS) transport must live in its own nested module — the
  exact same pattern already used by `fcm/`.

---

## 2. Current-state review (what exists vs. what is missing)

| # | Feature | Status | Existing surface | Gap / plan |
|---|---|---|---|---|
| 1 | Auto-update | ❌ absent | — | Build a self-contained updater (`update/` nested module) + `cmd update` signing + `appkit.yml update:` section + README. |
| 2 | Global shortcuts | ❌ absent | — | Port `golang.design/x/hotkey` into a purego `shortcut/` subpackage. |
| 3 | Native application menus | ❌ absent | `tray.Item` menu model exists (tray only) | Port `glaze/menu` into a purego `menu/` subpackage (macOS/Windows; Linux `ErrUnsupported`). |
| 4 | Multi-window | ✅ already supported | `App.Show` (multi), `appRuntime.views`, `View` handles, `ErrMultipleViews` (Android only) | Review, add a smoke test, document; optionally add small helpers. |

---

## 3. Feature 1 — Auto-update (highest value)

**Reference libraries (port only, no dependency):** `creativeprojects/go-selfupdate`
(discovery/semver/verify/rollback flow) and `minio/selfupdate` (atomic binary
replacement). Signing is **ed25519** (not ECDSA — the user specified ed25519),
binaries are served from **GitHub Releases**, the public key lives in
`appkit.yml`, and the private key lives in a **GitHub repository secret**.

### 3.1 Architecture split (important)

Because HTTPS is required for GitHub but `net/http`/`crypto/tls` are banned in
the library module, the updater is **split into two layers** exactly like the
existing `fcm/` precedent:

| Layer | Location | Module | May use net/http? | Responsibility |
|---|---|---|---|---|
| Signing / verification | `cmd` (sign) + `update/` (verify) | `cmd` and `update` | no (only `crypto/ed25519` etc.) | keygen, sign, verify, sha256 |
| Transport (discovery + download) | `update/` | **nested module `github.com/malivvan/appkit/update`** | yes (its own go.mod) | GitHub Releases API fetch, download, semver |
| Apply mechanic (atomic replace + rollback) | `update/` | nested module | — | replace running binary, keep `.old`, `Rollback()` |

`update/` is **standalone** (it does not import `appkit`; `appkit` does not
import `update`), mirroring `fcm/`. The app imports
`github.com/malivvan/appkit/update` directly and passes in the runtime facts
(current version, install path, public key, repo).

### 3.2 New config section: `appkit.yml` → `update:`

Extend `android/config.go`:

```go
// UpdateConfig controls the opt-in auto-update surface. The public key
// authenticates ed25519-signed release binaries; the private key lives in the
// GitHub repository secret APPKIT_UPDATE_PRIVATE_KEY and never ships.
type UpdateConfig struct {
    PublicKey string // hex-encoded ed25519 public key (from `appkit update keygen`)
    Repo      string // "owner/repo" for GitHub Releases
    Channel   string // "stable" (default) or "beta" (include prereleases)
    Asset     string // optional asset-name Go template; default derived from name/goos/goarch
}

// in Config:
Update UpdateConfig
hasUpdate bool // whether the update: section was present (for Marshal)
```

Wire it through `Parse` (read `update:` map → `public_key`, `repo`, `channel`,
`asset`), `Marshal` (emit the section when set), and `Validate` (decode the
public key: 64 hex chars → 32 bytes; reject otherwise).

### 3.3 Signing format (concrete)

- Key: ed25519. Private key = 32-byte seed; public key = 32 bytes (hex-encoded
  in `appkit.yml`, 64 chars).
- Signature: `ed25519.Sign(priv, binaryBytes)` → hex-encoded 64-byte signature.
- Release artifacts: the binary `{name}_{goos}_{goarch}[.exe]` plus a detached
  `{name}_{goos}_{goarch}[.exe].sig` (hex signature). Optionally a
  `SHA256SUMS`-style `{...}.sha256`.
- Trust root: the ed25519 signature alone (the binary bytes are what is signed;
  sha256 is a fast integrity re-check before apply).

### 3.4 New CLI: `appkit update` (in `cmd/`)

Add `newUpdateCmd()` and register it in `newRootCmd().AddCommand(...)`
(`cmd/main.go`). Subcommands (all use `crypto/ed25519`, `crypto/rand`,
`crypto/sha256`, `encoding/hex` — none forbidden):

```
appkit update keygen [--out PRIVATE_KEY_FILE]
    Generate an ed25519 keypair. Prints the PUBLIC key (hex) to stdout.
    Writes the PRIVATE key (hex seed) to --out (default: stdout, or refuse to
    mix them — require --out when writing a file). Guidance printed: store the
    private key in GitHub secret APPKIT_UPDATE_PRIVATE_KEY; paste the public
    key into appkit.yml's update.public_key.

appkit update public --key PRIVATE_KEY_FILE
    Print the public key (hex) for a private key seed.

appkit update sign --file BINARY [--key PRIVATE_KEY_FILE] [--out SIG]
    Sign BINARY bytes; write hex signature to SIG (default BINARY + ".sig").
    --key falls back to env APPKIT_UPDATE_PRIVATE_KEY.

appkit update verify --file BINARY --sig SIG --public HEX
    Verify the signature (used by CI and for manual checks).

appkit update sign-dir --dir RELEASE_DIR [--key ...]
    Sign every desktop binary in a release directory (pairs with the pack
    output). Convenience wrapper.
```

`cmd/cmd_update.go` (new file). Tests in `cmd/cmd_update_test.go` (sign→verify
round trip, tamper detection, keygen determinism of public-from-seed).

### 3.5 New module: `update/` (nested module)

```
update/
  go.mod          // module github.com/malivvan/appkit/update (go 1.27.1)
  update.go       // public API: Options, Manager, Release, Check/Apply/Rollback/Verify
  source.go       // GitHub Releases source (net/http) — discovery + download
  semver.go       // minimal semver parse/compare (ported from go-selfupdate)
  verify.go       // ed25519 verify + sha256 (stdlib only)
  replace.go      // atomic binary replacement + rollback (ported from minio/selfupdate)
  replace_*_test.go / semver_test.go / verify_test.go
```

Public API (sketch — executor fills in):

```go
package update

type Options struct {
    PublicKey    []byte // ed25519 public key (from appkit.yml update.public_key)
    Repo         string // "owner/repo"
    Current      string // current semver (e.g. injected via ldflags -X main.version)
    InstallPath  string // running binary path (os.Executable() by default)
    Channel      string // "stable" | "beta"
    AssetPattern string // optional Go template; default "{name}_{goos}_{goarch}"
}

type Release struct {
    Version string
    Asset   string // download URL of the binary
    Sig     string // download URL of the .sig
    Sha256  string // optional
}

func Check(ctx context.Context, o Options) (*Release, error) // nil if up to date
func Download(ctx context.Context, rel *Release) (binary, sig []byte, err error)
func Verify(o Options, binary, sig []byte) error // ed25519 + optional sha256
func Apply(o Options, binary []byte) error       // atomic replace, keep .old
func Rollback(o Options) error                   // swap .old back
func (m *Manager) ApplyAndRestart(...) error     // re-exec the new binary (optional)
```

Semantics to port precisely (reference `minio/selfupdate`):

- **Unix/Linux/BSD:** write the new binary to a temp file in the same directory,
  `chmod` to match, `fsync`, then `os.Rename` over the running binary (the
  running process keeps the old inode open). Move the old file to
  `{exe}.old` first for rollback. `Rollback` renames `.old` back.
- **Windows:** an in-use `.exe` cannot be overwritten but *can* be renamed:
  rename running exe → `{exe}.old`, then rename the temp file → `{exe}`, then
  (optionally) re-exec. Reference minio/selfupdate's Windows path; do not
  delete the `.old` (needed for rollback).
- **macOS:** if `InstallPath` is a bare Mach-O, use the Unix path; if it is
  inside an `.app`, replace `Contents/MacOS/<name>` and keep the old copy as
  `.old` beside it. Document codesigning implications (a resigned binary must
  be re-signed/notarized before this is fully production-safe).
- **Verification order:** ed25519 verify first (trust), then sha256 (integrity),
  then replace. Never replace on verify failure.

**Discovery (source.go):** query `https://api.github.com/repos/{owner}/{repo}/releases/latest`
(a `/releases` list filtered by `prerelease` when `Channel=="beta"`), pick the
latest semver greater than `Current`, and locate the binary asset + `.sig` asset
by pattern. Use a plain `net/http` client with a timeout and a configurable
`User-Agent`; respect `GITHUB_TOKEN` (env) for private repos/rate limits.

**semver.go:** port the small "parse dotted numeric + prerelease, compare"
routine (go-selfupdate's `versions.Compare` is the reference); do not pull
Masterminds/semver as a dependency.

### 3.6 CI / signing secret + release wiring (documentation, not code)

- GitHub secret `APPKIT_UPDATE_PRIVATE_KEY` = the hex ed25519 seed (from
  `appkit update keygen`). Public key goes into `appkit.yml update.public_key`.
- Release workflow (`.github/workflows/ci.yml` — the tagged-release path) gains a
  step: for each desktop artifact built for a `v*` tag, run
  `appkit update sign --file <binary>` (reading the secret), and upload
  `<binary>` + `<binary>.sig` to the GitHub release.
- Note: this plan documents the workflow changes; the executor should add the
  CI steps only if `ci.yml` already builds desktop binaries for tags (it does —
  see the "On tagged releases" section of README).

### 3.7 `update/` tests

- `verify_test.go`: sign with a throwaway key (stdlib), verify OK, flip a byte
  → verify fails; wrong public key → fails.
- `semver_test.go`: table of comparisons (`1.2.3` vs `1.2.4`, prerelease
  ordering, `v`-prefix stripping).
- `replace_test.go`: in a temp dir, "install" a fake current binary, `Apply` a
  new one, assert the file bytes changed and `{exe}.old` exists, then
  `Rollback` and assert restoration. (Windows/macOS-specific replace paths are
  compile-guarded and best-effort unit-tested where possible.)
- `source_test.go`: point the source at an `httptest.Server` serving a fake
  release payload; assert discovery picks the newer version and downloads the
  right assets. (`update/` may use `net/http`/`httptest` — it is its own module.)

### 3.8 `cmd` tests

- Sign/verify round trip; verify rejects tampering; `public` derives the right
  key from a seed; `keygen` produces a valid 32-byte seed + 32-byte public key.
- Config round trip: `Parse`/`Marshal` of the `update:` section; `Validate`
  rejects a bad public key.

---

## 4. Feature 2 — Global shortcuts (`shortcut/` subpackage, purego)

**Reference (API-shape only, no dependency):** `golang.design/x/hotkey`.
**Confirmed approach:** port it in purego, because the original uses cgo on
macOS/Linux (violating rule 1).

### 4.1 New subpackage `shortcut/`

Mirror the `tray/`/`dialog/` file layout:

```
shortcut/
  shortcut.go            // shared API + types (no build tag)
  shortcut_darwin.go     // Carbon RegisterEventHotKey via purego
  shortcut_windows.go    // RegisterHotKey + WM_HOTKEY via golang.org/x/sys/windows
  shortcut_linux.go      // X11 XGrabKey via purego libX11 (X11 only)
  shortcut_other.go      // ErrUnsupported (freebsd/netbsd + any fallthrough)
  shortcut_test.go       // pure unit tests (modifier/keysym mapping)
```

Public API (reference hotkey's shape, trimmed):

```go
package shortcut

var ErrUnsupported = errors.New("shortcut: not supported on this platform")

// Modifier is a bit set; Key is a platform-independent key constant set.
type Hotkey struct {
    Mods []Modifier // ModCtrl, ModShift, ModAlt, ModSuper (macOS: ModCmd aliases ModSuper)
    Key  Key        // e.g. KeyS, KeySpace, KeyF5
}

// Register registers a global hotkey. It returns an unregister func and an
// error; on unsupported platforms it returns ErrUnsupported. The handler runs
// on a dedicated pump goroutine.
func Register(h Hotkey, handler func()) (unregister func(), err error)
```

Semantics (ported from hotkey + documented caveats):

- **macOS:** `Carbon.framework` `RegisterEventHotKey` (keyCode from
  `kVK_*` + modifier bits) + `InstallEventHandler` +
  `GetEventDispatcherTarget`, all loaded via `purego.Dlopen`/
  `purego.RegisterLibFunc` (no cgo). Requires **Accessibility / Input Monitoring**
  permission on modern macOS (document it; `Register` returns a clear error when
  the registration fails). Events are pumped on a run loop the package owns.
- **Windows:** `RegisterHotKey` (via `golang.org/x/sys/windows`, already a dep)
  with a hidden message-only window + `GetMessage`/`WM_HOTKEY` pump on a
  dedicated goroutine. No window focus required.
- **Linux:** X11 `XGrabKey`/`XUngrabKey` + `XSelectInput` on the root window,
  keysym → keycode via `XKeysymToKeycode`, `XNextEvent` pump, all via `purego`
  dlopen of `libX11.so.6`. **Wayland returns `ErrUnsupported`** (documented).
- **FreeBSD/NetBSD/others:** `ErrUnsupported` (matches repo policy).

### 4.2 Integration with appkit's event loop

- The package is standalone (like `tray`), so it does **not** need `App` changes:
  `Register` runs its own pump goroutine and the handler re-enters the UI
  thread via `View.Window(func(unsafe.Pointer))` or the goroutine-safe `View`
  methods (document this in the package doc, referencing the threading rule).
- On macOS, reuse the same `selectorCache`/objc-runtime conventions as
  `lib_darwin.go` for consistency (though Carbon is C-ABI, so `purego` dlopen
  is the primary path).

### 4.3 `shortcut/` tests

- Pure mapping tests (modifier bit packing, key name → keycode tables, X11
  keysym mapping) that run everywhere.
- Registration smoke tests self-skip when the platform/display is unavailable
  (guard like the existing GUI tests; `-short` skippable). Linux CI runs them
  under Xvfb where X11 is available.

---

## 5. Feature 3 — Native application menus (`menu/` subpackage, purego)

**Reference (port only, no dependency):** `glaze/menu` (macOS `NSMenu`,
Windows Win32 menu; Linux `ErrUnsupported`).

### 5.1 New subpackage `menu/`

```
menu/
  menu.go            // shared API + types
  menu_darwin.go     // NSApplication main menu / NSMenu + NSMenuItem via objc
  menu_windows.go    // CreateMenu/AppendMenu/SetMenu via purego Win32
  menu_other.go      // ErrUnsupported (Linux/BSD/Android)
  menu_test.go       // model/marshal unit tests
```

Public API (kept consistent with `tray.Item` so the two feel the same):

```go
package menu

var ErrUnsupported = errors.New("menu: not supported on this platform")

type Item struct {
    Label      string
    Key        string   // optional keyboard shortcut, e.g. "Cmd+Q", "Ctrl+N" (see Accelerator)
    Enabled    bool     // default true
    Checked    bool
    Separator  bool
    Submenu    []Item
    OnClick    func()
}

// Set installs the application menu (macOS: the global menu bar; Windows: the
// menu attached to the view's window). On Linux/BSD it returns ErrUnsupported.
func Set(id string, items []Item) error

// Remove tears the menu down.
func Remove()

// Attach attaches a menu to a specific window (Windows). macOS ignores it (one
// global menu bar). Linux returns ErrUnsupported.
func Attach(view windowHandle, items []Item) error
```

### 5.2 Per-platform (ported from glaze/menu)

- **macOS:** build the menu bar with `NSApplication`/`NSMenu`/`NSMenuItem`
  through the existing objc runtime helpers (`purego/objc`; `lib_darwin.go`
  already models the objc class/selector calling convention). Set
  `NSApp.mainMenu`. Accelerators map to `keyEquivalent`/`keyEquivalentModifierMask`.
  The callback (`OnClick`) must be dispatched onto appkit's UI thread
  (`View.Window`) or the goroutine-safe methods.
- **Windows:** `CreateMenu` + `InsertMenu`/`AppendMenu` + `SetMenu(hwnd, hmenu)`
  via purego (the existing `lib_windows.go` already does purego Win32, e.g.
  window creation). The `HWND` comes from `View.Window(func(wnd unsafe.Pointer))`.
  WM_COMMAND dispatch calls the matching `OnClick`. **Only framed windows
  (`View.Frame`) show a menu bar on Windows** (documented).
- **Linux/BSD:** `ErrUnsupported`. Document that the Linux path is `App.Tray`
  menus plus an in-page menu bar (HTML), matching the repo's tray-menu guidance.

### 5.3 `menu/` tests

- Model unit tests (item tree validation, accelerator parsing) run everywhere.
- Native smoke tests self-skip without a display, mirroring the GUI-test rules.

---

## 6. Feature 4 — Multi-window (review + close gaps)

### 6.1 Current state (verified)

Multi-window **already works** on desktop:

- `App.Show(view)` creates and wires a new `webview` per call and registers it
  in `appRuntime.views`; calling `Show` on an already-shown view re-reveals it.
- Each `View` has independent `Bind`, `URL`, `Events` (via its own bridge),
  and handle methods (`Close/Hide/Show/Focus/Eval/Navigate/Dialog`).
- `Exit` quits when the last window closes (`windows` counter).
- `ErrMultipleViews` is returned only on Android (one fullscreen Activity).

So the "gap" is **not missing functionality**; it is documentation + a small
robustness audit. The plan:

1. **Review** `newView`/`Show`/`Close` on `lib_unix.go`, `lib_windows.go`,
   `lib_darwin.go` for any per-process assumptions that break with N>1 views
   (e.g. a single global HWND/NSApp/GTK state). Fix only what is actually
   broken; there is no known bug.
2. **Add a demo/selftest case**: extend `demo --selftest` (desktop) to open a
   second, small view, round-trip a binding/event through it, and close it —
   asserting multi-view wiring (bindings/events independent per view). This is
   the "user-visible feature" test the AGENTS.md demo contract asks for.
3. **Document** multi-window in README (a short "Multi-window" subsection): how
   to open several views, that each has its own `Bind`/events/URL, the
   window-lifecycle memory policy (already present), and that Android is
   single-view.
4. **Optional small helper** (only if the review finds a real need): e.g. a
   `View` accessor or a `view.Close()` idempotence fix. Do not add a
   parent/child window system — that is out of scope per the task's own
   "architectural choice" note.

---

## 7. README documentation (deliverable)

Add a new **"Auto-update"** subsection (under **Desktop services**) and short
subsections for shortcuts, menus, and multi-window. The auto-update doc is the
primary ask and must cover, step by step:

1. **One-time key setup**
   ```sh
   appkit update keygen --out update-key.hex
   # -> prints public key (hex); store update-key.hex in the GitHub secret
   #    APPKIT_UPDATE_PRIVATE_KEY
   ```
2. **appkit.yml**
   ```yaml
   update:
     public_key: <64-hex-char public key>
     repo: owner/repo          # GitHub Releases
     channel: stable           # stable | beta
   ```
3. **Signing releases** (done in CI on tagged releases)
   ```sh
   appkit update sign --file dist/myapp_linux_amd64   # -> myapp_linux_amd64.sig
   ```
   plus the CI/`gh release upload` snippet (private key from the secret).
4. **Runtime usage**
   ```go
   import "github.com/malivvan/appkit/update"
   rel, err := update.Check(ctx, update.Options{ /* public key, repo, current version */ })
   if rel != nil {
       _ = update.Apply(o, downloaded) // or Manager.ApplyAndRestart
   }
   ```
   with a note that the version is injected via `-ldflags -X main.version=...`
   (the CLI's `version` variable is the same pattern).
5. **Security model** — ed25519 trust root, private key never ships, signature
   per binary, `crypto/tls`-free library (transport lives in the `update/`
   module), atomic replace + rollback.
6. **Caveats** — macOS `.app` re-signing/notarization, Windows in-use exe
   rename+restart, GitHub API rate limits/`GITHUB_TOKEN`.

Also add short **"Global shortcuts"** (API + macOS Accessibility permission +
Wayland unsupported), **"Native menus"** (macOS/Windows; Linux → tray + in-web),
and **"Multi-window"** subsections, and add all four to the README **Contents**
list under Desktop services.

---

## 8. Ordering / phases

Work in dependency order; each phase leaves the tree green and buildable.

- **Phase 0 — Config + CLI signing (`cmd`):** `UpdateConfig` in `android/config.go`
  (+ Parse/Marshal/Validate) and `cmd/cmd_update.go` (`keygen/public/sign/verify/
  sign-dir`) with tests. No library changes yet. Verify `make cmd-build cmd-vet
  cmd-test` and `make check-imports`.
- **Phase 1 — Updater module (`update/`):** `go.mod`, `semver.go`, `verify.go`,
  `source.go`, `replace.go`, `update.go`, tests. Verify `cd update && go build
  ./... && go test ./...`; add `Makefile` targets `update-build`/`update-test`.
  `check-imports` must stay green (update/ is a nested module).
- **Phase 2 — Global shortcuts (`shortcut/`):** purego port (darwin/windows/
  linux X11/other) + tests. Verify `go test ./...` and the full cross matrix
  (`make cross cross-bsd`) — the new purego files must compile for every
  desktop GOOS with `CGO_ENABLED=0`.
- **Phase 3 — Native menus (`menu/`):** purego port (darwin/windows/other) +
  tests. Same verification.
- **Phase 4 — Multi-window:** review + demo selftest + README.
- **Phase 5 — README + Makefile + final verification:** add the Auto-update /
  shortcuts / menus / multi-window docs, update the Makefile `.PHONY`, and run
  the full definition-of-done.

---

## 9. Definition of done

```bash
gofmt -l .                                   # nothing printed
go vet ./...
go test ./...                                # library incl. new shortcut/menu unit tests
go test -short ./...
go test -run 'Script|Bridge' -count=1 .
make bench
make check-imports                            # still green: no net/http or crypto/tls in . or cmd
make cross cross-bsd                          # desktop matrix incl. new purego files
make cross-android                            # Android tooling path unaffected
make cmd-build cmd-vet cmd-test               # incl. cmd_update_test.go
make update-build update-test                 # the nested update/ module
# manual/CI: xvfb-run -a go test ./...        # Linux GUI tests (shortcut/menu self-skip)
```

---

## 10. Risks & caveats

- **cgo is never introduced.** `shortcut/` and `menu/` are purego; `update/` is a
  nested module (the only place `net/http`/`crypto/tls` may appear, mirroring
  `fcm/`). `check-imports` stays green.
- **Wayland:** global shortcuts are X11-only on Linux; `ErrUnsupported` on
  Wayland (documented). A future XDG GlobalShortcuts portal (e.g. `gsportal`) is
  noted as out of scope.
- **macOS permissions:** global hotkeys require Accessibility/Input Monitoring;
  `Register` surfaces a clear error rather than silently failing.
- **macOS `.app` updates:** replacing a signed bundle's binary breaks the
  signature; document that production apps must re-sign/notarize, or ship the
  updater for raw binaries first.
- **Windows in-use binary:** replacement uses rename-then-swap + restart; never
  deletes the `.old` so `Rollback` works.
- **No silent network:** `update.Check`/`Apply` are always caller-invoked; the
  library does not auto-update or phone home.
- **Error philosophy:** unsupported platforms return `ErrUnsupported` (shortcut
  on Wayland/BSD, menu on Linux); real failures return wrapped errors.
