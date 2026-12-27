# PLAN.md — Codebase review: correctness, performance & security fixes

> **Audience.** This plan is written to be executed by an AI coding agent
> (deepseek-flash under Reasonix) with no prior context. Each finding below
> names the exact file/function, the problem, its impact, and a concrete fix.
> Read the whole document before changing code. Work top-to-bottom by priority,
> and re-run the definition-of-done at the end of each priority band.
>
> **Scope.** A full pass over the appkit repository for correctness,
> performance, and security issues, plus things that could cause those issues
> later. Findings are grouped by severity. Most are small and surgical; a few
> are hardening/defense-in-depth given that many inputs are developer-supplied
> (not attacker-supplied) in a WebView host.

---

## Progress

- [x] **S1+S2+S5** — validate `App.Events`, clean `app://` paths, slugify scope app dir.
- [x] **S3+S4** — sanitize packer names/.desktop Exec; single-instance hardening.
- [x] **C1+C2+C3+P1** — template cache, workQueue compaction, pin drain, icon bounds.
- [x] **C4+C5+C6+C7** — update streaming, shortcut poll, macOS pools, version token.
- [x] **S6/P2/P3/P4** — constant-time session compare + P2/P3/P4 doc notes.
- [x] **Final review** — verify, fix gaps, final commit.

### Review notes (implementation fixes vs. the plan text)

- **S3** validation uses a traversal-focused check (reject path separators,
  control chars, `..`, surrounding whitespace) rather than the plan's suggested
  `^[A-Za-z0-9._ -]*$` regex — it blocks writing outside the output dir while
  not rejecting existing display-ish package names.
- **C3** drains the pinned-response registry only when the **last** unix webview
  engine is destroyed (guarded by the engine registry), not on every view's
  destroy, because pinned buffers are process-global and might still be
  referenced by another live view.
- **C5** uses `golang.org/x/sys/unix` `Poll` on the X connection fd plus a wake
  pipe (event-driven) instead of a sleep loop; Linux still cross-builds.
- **C6** wraps only macOS menu construction in an `NSAutoreleasePool` —
  `shortcut_darwin.go` allocates no objc objects (pure Carbon C ABI).

**Verification run (all pass):** `gofmt -l .`, `go vet ./...` (and darwin/windows
for `systray/`+`shortcut/`), `go test -short ./...`, `go test -run 'Script|Bridge'
-count=1 .`, `make bench`, `make check-imports`, `make cross cross-bsd`,
`make cross-android`, `make cmd-build cmd-vet cmd-test`, `make update-build
update-test`, `make fcm-build fcm-test`, and `go test -race` on `systray/`,
`shortcut/`, `android/`, and `update/`.

---

## 1. Findings summary (priority order)

| ID | Severity | Area | One-line |
|---|---|---|---|
| S1 | Medium | `bind_events.go` | `App.Events` global is interpolated unescaped into page-evaluated JS |
| S2 | Low | `app_content.go` | `app://` path is not cleaned before `fs.ReadFile` (traversal on custom FS) |
| S3 | Low | `cmd/pack_*.go` | Packer output paths are built from unsanitized config names (write-outside-output-dir) |
| S4 | Low | `app_instance_unix.go` | Single-instance socket chmod-after-listen window; `App.Exec` panic crashes process; cred-fallback trusts |
| S5 | Low | `bind_core.go` | `$APPCONFIG`/`$APPLOCALDATA`/… scope vars join an unsanitized `App.Name` |
| C1 | Minor | `app_content.go` | Template cache clears *all* entries at cap (thundering re-parse) |
| C2 | Minor | `bind_core.go` | `workQueue` reslice retains the backing array at peak size until drained empty |
| C3 | Minor | `lib_unix_pin.go` | Pinned-response registry only released by GDestroyNotify (no teardown drain) |
| C4 | Minor | `update/source.go` | `Download` buffers the whole binary (up to 1 GiB) in memory |
| C5 | Minor | `shortcut/shortcut_linux.go` | 20 ms `XPending` poll per registered hotkey (busy wake loop) |
| C6 | Minor | `systray/systray_darwin.go`, `shortcut/shortcut_darwin.go` | objc objects allocated without an autorelease pool on the calling goroutine |
| C7 | Info | `update/update.go` | `{version}` asset token formatting can mismatch GitHub tag spelling |
| P1 | Minor | `app_icon.go` | `scaleIconPNG` has no source-dimension cap and uses a naive box filter |
| P2 | Info | `app_content.go` | Assets re-read from the FS on every request (templates are cached; bytes are not) |
| P3 | Info | `bind_core.go` | `matchGlobSegments` `**` recursion is worst-case O(n²) (bounded in practice) |
| P4 | Info | `update/source.go` | Default 30 s client with no per-request user agent override on download is fine; document only |

Everything else that was reviewed is behaving correctly (notably: the binding
kind-dispatch and name-validation surface, the navigation/origin policy, CSP
injection, the argument-scope path/URL matcher, the single-instance message
bounding, and the Android permission-gating) and needs no change.

---

## 2. Security fixes

### S1 — `App.Events` is interpolated unescaped into evaluated JavaScript

**Files:** `bind_events.go` (`buildEventsScript`, `(*events).Emit`),
`app_security.go` (`validateSecurity`), `app_core.go` (`snapshotSetup`).

**Problem.** `App.Events` renames the page-side events global. That string is
substituted into two pieces of JavaScript that run in the page:

- `buildEventsScript` does `strings.ReplaceAll(tpl, "__API__", global)`, and
- `(*events).Emit` builds
  `"(function(){var g=window." + e.global + ";…})()"`.

Neither is validated or escaped. `App.Events` is developer-supplied (not
page-controlled), so this is not remotely exploitable, but a value like
`"events;alert(1)//"` would inject script, and an innocent value with spaces or
dots silently breaks the bridge (`window.foo bar`). It is a footgun that will
bite later.

**Fix.** Validate `App.Events` once, in `validateSecurity` (or `snapshotSetup`):
it must be empty or a valid JavaScript identifier (regexp
`^[A-Za-z_$][A-Za-z0-9_$]*$`). Reject otherwise with a clear error. Also stop
doing string substitution for the property access in `Emit`: use the validated
identifier (or `jsonQuote`) so the two sites stay consistent. Add a test in
`app_security_test.go` / `bind_test.go` that an invalid `App.Events` fails
`App.Show` and a valid one round-trips.

### S2 — `app://` path is not cleaned before `fs.ReadFile`

**File:** `app_content.go` (`fsContentFunc`).

**Problem.** `name := strings.TrimPrefix(u.Path, "/")` is handed straight to
`fs.ReadFile(root, name)`. `embed.FS` and `os.DirFS` reject `..`/invalid paths
via `fs.ValidPath`, but `App.FS` accepts any `io/fs.FS`, including a custom
implementation that does not — in which case `app://app/../../etc/passwd` could
escape the content root.

**Fix.** Normalize defensively: `clean := path.Clean("/" + u.Path)`, then reject
when `clean` is `"/"` handled as `index.html`, when it contains a `..` segment,
or when it does not satisfy `fs.ValidPath(strings.TrimPrefix(clean, "/"))`. Serve
only after validation. Add a test with a permissive FS that records the
requested name, asserting `..` and absolute paths never reach it.

### S3 — Packer output paths are built from unsanitized config names

**Files:** `cmd/pack_nfpm.go` (`packLinux`, `desktopEntry`),
`cmd/pack_msi.go` (`packWindows`), `cmd/pack_macos.go` (`packDarwin`,
`writeMacAppBundle`).

**Problem.** `cfg.Name`, `cfg.Package.Name`, and `cfg.Package.Binary` flow
directly into `filepath.Join(outputDir, …)`, `"/Program Files/"+installDir+"/"+exeName`,
and `desktopEntry`'s `Exec=%s`/`Name=%s` lines. A config value containing `../`,
a path separator, or shell metacharacters can (a) write files outside the output
directory, or (b) produce a malformed `.desktop`/MSI. Config is developer-owned,
so severity is low, but a shared/branch config or a typo could cause real
surprises.

**Fix.** Add a small validator used by all packers: `name`/`binary` must match
`^[A-Za-z0-9][A-Za-z0-9._ -]*$` and must not contain `/`, `\`, or `..`. Enforce
it in `Config.Validate` (or a shared `validatePackageName`) so `pack` fails
loudly. Escape the `.desktop` `Exec` value (`desktopEntry`) with a minimal
`.desktop` quoting helper (wrap in double quotes and escape `"` and `\`).
Add tests in `cmd/pack_test.go` asserting a malicious name is rejected.

### S4 — Single-instance hardening

**File:** `app_instance_unix.go` (`acquireInstanceLock`, `serveInstanceSocket`,
`peerTrusted`).

**Problems.**
1. The socket is created by `net.Listen` and then `os.Chmod(0o600)` — there is a
   brief window where the socket file has the umask default before it is
   tightened (the runtime dir is 0700/private, so risk is minimal, but the order
   is fragile).
2. `onMessage` (the user's `App.Exec`) is invoked in a fresh goroutine with no
   `recover`; a panic there crashes the whole process.
3. `peerTrusted` returns `true` when `peerUID` is unsupported (falls back to the
   private directory guarantee). This is intentional but must be documented as a
   hard dependency on the 0700 dir.

**Fix.** (1) Pass the 0600 mode into socket creation where possible, or chmod
immediately and document the invariant. (2) Wrap the `onMessage` call in
`defer recover()` with a logged error. (3) Add a comment tying the `true`
fallback to `privateFallbackDir`'s ownership/permission checks. Update
`app_instance_unix_test.go` to cover a panicking `Exec` not killing the process.

### S5 — Scope `$APPCONFIG`/`$APPLOCALDATA`/`$APPDATA`/`$APPCACHE` join an unsanitized `App.Name`

**File:** `bind_core.go` (`scopeVars`).

**Problem.** `appDir := strings.TrimSpace(appName)` is joined via
`filepath.Join(cfg, appDir)` (and `filepath.Join(cache, appDir)`) with no
sanitization. An `App.Name` of `"../../etc"` would make `$APPCONFIG`-family
scope vars resolve outside the intended per-app config directory, which a strict
view's path scopes would then treat as in-scope.

**Fix.** Slugify `appDir` with the existing `slugifyAutostart`-style helper (or a
new `slugifyAppDir`) so it cannot contain separators or `..`. Add a unit test.

### S6 (Info) — Session-token comparison is not constant-time

**File:** `app_security.go` (`sessionOK`).

**Fix (optional).** Compare with `crypto/subtle.ConstantTimeCompare`. This is a
local, low-stakes comparison; note it for completeness.

---

## 3. Correctness fixes

### C1 — HTML template cache evicts everything at capacity

**File:** `app_content.go` (`parsedTemplate`).

**Problem.** `if len(cache.entries) >= templateCacheSize { clear(cache.entries) }`
wipes the whole cache, so an app with >256 HTML pages re-parses them in waves.

**Fix.** Evict a single arbitrary entry (map iteration is non-deterministic in
Go, which is fine for a cache) instead of clearing all, or drop the entry just
replaced. Keep the cap.

### C2 — `workQueue` backing array is retained at peak size

**File:** `bind_core.go` (`workQueue.drain`).

**Problem.** `q.tasks = q.tasks[1:]` keeps the same backing array (and the peak
memory it implies) until the queue fully drains to empty. A single large burst
followed by low traffic pins that memory for the process lifetime.

**Fix.** Periodically compact: when the queue length drops below half of the
capacity, copy the remaining elements into a fresh slice of the current length
(or use a ring/`container/list`). Low priority; guarded by `maxQueuedCalls` so
it is bounded.

### C3 — Pinned-response registry has no teardown drain

**File:** `lib_unix_pin.go` (`pinResponse`/`releasePinnedResponse`).

**Problem.** Entries are only removed when GLib calls the stream's destroy
notify. If an engine is torn down without the notify firing (e.g. a navigation
that abandons a pending stream), the `pinnedResponse` (and its pinned slice)
leak.

**Fix.** On webview destroy (where `lib_unix.go` already tears the engine down),
drain `pinnedResp` under the mutex, calling `Unpin` for each entry. Keep
`releasePinnedResponse` idempotent (delete-then-release, already the case).

### C4 — `update.Download` buffers the whole binary in memory

**File:** `update/source.go` (`Source.download`), `update/update.go`
(`Manager.Download`).

**Problem.** `download` does `io.ReadAll(io.LimitReader(..., maxAssetBytes+1))`
and `Manager.Download` keeps the binary in memory until `Apply` writes it. A
1 GiB asset momentarily requires ~1 GiB RAM (plus the signature and the replace
path's temp copy).

**Fix.** Stream to a temp file in the install directory: `download` (or a new
`downloadTo`) writes through `io.Copy` with the same limit into a temp file and
returns its path; `Apply` verifies the signature by streaming/reading once and
then renames. Keep `Download` (in-memory) for tests, or change its signature to
return a temp-file handle. Add a test for the oversize path.

### C5 — Linux shortcut uses a 20 ms busy poll per registration

**File:** `shortcut/shortcut_linux.go` (`register`).

**Problem.** The pump loop does `XPending` then `time.Sleep(20ms)` when idle, so
each registered hotkey wakes the process ~50×/s doing nothing.

**Fix.** Use the X11 connection file descriptor (`XConnectionNumber`) with a
blocking `select`/`epoll` on a `netpoll`-style wait, or raise the idle sleep to
~100 ms with an immediate re-check after events. (Purego binding for
`XConnectionNumber` is trivial.) Alternatively register all hotkeys on one
shared display + goroutine so the cost is amortized. Document the trade-off.

### C6 — macOS menu/shortcut allocate objc objects without an autorelease pool

**Files:** `systray/systray_darwin.go` (NSMenu construction, `ensureMenuDelegate`),
`shortcut/shortcut_darwin.go` (NSString/NSMenu allocation if added).

**Problem.** `NSMenu`/`NSMenuItem`/`NSString` objects are `alloc/init`-ed (not
`autorelease`d) on whichever goroutine calls `Set`/`Register`. They are never
released, and creating autoreleased objects off the main thread without a pool
leaks and may log runtime warnings.

**Fix.** Wrap native construction in an `NSAutoreleasePool` (allocate, `init`,
`drain`) exactly as `lib_darwin.go` does for view construction, and retain the
menu items for the process lifetime via the existing package globals. Add a
comment documenting the ownership model.

### C7 — `{version}` asset token vs GitHub tag spelling

**File:** `update/update.go` (`assetName`, `Manager.Check`).

**Problem.** `assetName` substitutes `{version}` with `SemVer.String()` (no `v`
prefix), while `Release.Tag` keeps the raw tag (often `v1.2.3`). An asset
pattern that uses `{version}` against a repo that tags `v1.2.3` and names assets
with the `v` prefix would never match.

**Fix.** Document precisely, and/or try both spellings when `{version}` is used
(compute the candidate asset name for `ver.String()` and, if the tag had a `v`
prefix, for `"v"+ver.String()`). Add a test.

---

## 4. Performance / robustness fixes

### P1 — `scaleIconPNG` has no source bound and uses a naive filter

**File:** `app_icon.go` (`scaleIconPNG`).

**Fix.** Cap the source dimensions (e.g. reject `> 4096×4096` after
`png.DecodeConfig`) to bound decode + the box-filter cost; use nearest/simple
area sampling (already box-averaged). A tiny amount of code; the icon is
developer-supplied so this is purely a DoS/robustness guard.

### P2 — Assets are re-read from the FS per request

**File:** `app_content.go` (`fsContentFunc`).

**Fix (optional).** The HTML parse is cached; the raw bytes are not. For apps
with many views/reloads, add a small LRU byte cache (or accept the current cost
and document). Low priority — most backends already hold a pinned/cached path
and `embed.FS` reads are cheap.

### P3 — `matchGlobSegments` `**` recursion is worst-case O(n²)

**File:** `bind_core.go` (`matchGlobSegments`).

**Fix (optional).** Memoize or convert to a DP matcher. Scope globs are short and
developer-defined, so this is a theoretical bound only; note it and leave unless
path scopes are exposed to untrusted inputs.

### P4 — Document the update transport defaults

**File:** `update/source.go`.

**Fix.** Nothing to change; ensure the README/package doc states the 30 s timeout,
the 1 GiB asset cap, and `GITHUB_TOKEN` support (already documented in README).

---

## 5. Definition of done

```bash
gofmt -l .                                   # nothing printed
go vet ./...                                 # and GOOS=darwin / GOOS=windows
go test -short ./...                         # and go test -race ./systray/ ./shortcut/ ./android/
go test -run 'Script|Bridge' -count=1 .
make bench
make check-imports
make cross cross-bsd
make cross-android
make cmd-build cmd-vet cmd-test
make update-build update-test
make fcm-build fcm-test
```

Add/extend tests for each fixed behavior (S1 invalid `App.Events`; S2 traversal
rejection; S3 malicious packer name; S4 panicking `Exec`; S5 slugified scope
vars; C4 oversize download; C7 `{version}` matching), and keep every existing
test green. GUI tests must stay self-skipping headless (the only environment
failure to expect is the pre-existing desktop GTK `TestCreationTimeGeometry`
under a headless CI without a window manager).

---

## 6. Suggested execution order

1. **S1 + S2 + S5** (binding/security surface, smallest blast radius, tests
   already in the right files).
2. **S3 + S4** (packers + single-instance; config validation + recover).
3. **C1 + C2 + C3 + P1** (small correctness/perf in core).
4. **C4 + C5 + C6 + C7** (the newer `update`/`shortcut`/`menu` packages).
5. Full definition-of-done pass and a final commit.
