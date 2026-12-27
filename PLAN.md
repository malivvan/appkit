# PLAN — Performance optimization for appkit

> Status: implemented. Phases 0–6 are in the tree; implementation notes and the
> deliberate deviations are recorded in §0.1.
> Audience: a Reasonix agent (deepseek-flash) maintaining the work. Every
> section names concrete files, functions, measurements and acceptance criteria.

## 0.1 Progress tracker & implementation notes

- [x] Phase 0 — Measurement (benchmarks, startup/memory procedures)
- [x] Phase 1 — Per-call overhead (payload-appropriate transport)
- [x] Phase 2 — Minimize round-trips (batch, combine, push) + asset paths
- [x] Phase 3 — Startup (defer engine init, defer icon/tray work)
- [x] Phase 4 — Memory (lifecycle policy, WebKitGTK caps, Android renderer)
- [x] Phase 5 — Rendering (GPU profile, Android acceleration)
- [x] Phase 6 — Verification (bench smoke in `make bench`/CI, docs, demo check)

Implementation notes and deliberate deviations:

- **Phase 0 — measurement.** `bind_bench_test.go` adds headless Go benchmarks
  (`WrapBindingCall`, `CallBindingReplyScript`, `WorkQueueDrain`,
  `ReplyQueueBatch`, `ContentServe`), `TestReplyQueueCoalescesInOrder`,
  `TestReplyScriptEmbedsRawJSON`, and the Node-driven `TestBridgeJSMicroBench`.
  `make bench` runs `go test -short -run '^$' -bench . -benchtime=1x .`; CI
  runs it as a smoke step. `bench/STARTUP.md` records the baseline numbers and
  the manual startup-breakdown procedure; `bench/MEMORY.md` documents the
  memory-soak procedure and the current platform configuration.
- **Phase 1 — encode path.** `replyScript` now embeds the marshaled JSON (or
  `jsonQuote(error)`) as a raw JS expression and `onReply` no longer calls
  `JSON.parse`; in-repo JS test harnesses were updated to the raw-value
  contract. The raw `ArrayBuffer` binary-return path remains deferred (§12.3)
  and large `[]byte` returns are documented as unsuitable for JSON bindings.
  README documents the payload/batching/push guidance.
- **Phase 2 — round-trips & assets.** `replyQueue` + a single per-view reply
  loop (`resolve` shared in `bind_bridge.go`, `evalReplyBatch` in each engine)
  coalesce bursts into one script evaluation while preserving FIFO order; each
  engine's `Eval` is still invoked in its safe context (dispatched to the UI
  loop on Unix/macOS/Windows, directly from the loop goroutine on Android as
  before). Linux/BSD scheme responses use `lib_unix_pin.go` (`runtime.Pinner` +
  a GLib destroy callback) to hand response bytes to `g_memory_input_stream_new_from_data`
  without the old `g_memdup` copy. Android's `AppkitPathHandler` reuses an
  immutable static header map and only copies it when CSP is present. The demo
  polling audit found no Go-state polling (only explicit test timeouts), so
  only the docs guidance changed. Review pass: the per-view reply loop stops
  on `Destroy` (`stopReplies`), and the Linux scheme handler releases the
  pinned buffer when stream creation fails.
- **Phase 3 — startup.** `App.begin` only creates the runtime scope;
  `appRuntime.ensureEngine` runs `ensureInit` from `start` (first `Show`/`Wait`)
  and from `Backend()`, so `Copy`/`Paste`/`Notify`/`Open`/`Reveal` no longer
  dlopen the WebView stack. `Quit` wakes the UI loop only while `Wait` is
  pumping. Icon installation and tray-icon scaling moved to `startIcons`, a
  background goroutine after the first view is wired, with the native
  `setAppIcon` call dispatched to the view's UI loop; `Wait` waits for the tray
  icon via `trayIconForWait` (or scales synchronously for `Wait` without
  `Show`). The `View.Hidden`/hidden-then-show flag is deferred as allowed by
  §12.3; README documents hiding right after `Show` and showing in `Ready`.
- **Phase 4 — memory.** WebKitGTK sets `WEBKIT_CACHE_MODEL_DOCUMENT_VIEWER` on
  the web context and applies `WebKitMemoryPressureSettings` (512 MB limit,
  0.5 kill threshold, Dlsym-gated for WebKitGTK ≥ 2.34) before the first web
  view. Android sets `android:hardwareAccelerated="true"`,
  `WebSettings.setRenderPriority(HIGH)`, `setRendererPriorityPolicy(
  RENDERER_PRIORITY_BOUND, true)` (API 26+) and handles `onRenderProcessGone`
  by recreating the activity. WebView2 suspend/resume is deferred (§12.3) and
  CSS audit found no compositor-layer triggers in the demo. README documents
  the window lifecycle policy.
- **Phase 5 — rendering.** `app_unix.go` adds `applyGPUProfile` /
  `configureGPUEnv` / `detectGPU` (called from Unix `ensureInit` before any
  library load): NVIDIA detection (or `APPKIT_GPU_PROFILE`) sets only
  `__NV_DISABLE_EXPLICIT_SYNC=1`; the blanket `WEBKIT_DISABLE_DMABUF_RENDERER`
  / `WEBKIT_DISABLE_COMPOSITING_MODE` workarounds are never set by appkit.
  Unit tests cover auto-detection, overrides, existing-value preservation and
  the no-blanket-workaround rule. README documents the composite-collapse
  diagnostic and GPU profile.
- **Phase 6 — verification.** `make bench` + CI smoke step, README/AGENTS
  updates, demo self-test `bridge burst (perf smoke)` step, and the
  `bench/` procedure docs. `TestGenerateIncludesSecurityHooks` additionally
  asserts the Android manifest hardware acceleration, render priority/renderer
  priority policy/`onRenderProcessGone`, and `BASE_HEADERS`.
- **Still deferred:** raw `ArrayBuffer` binary returns, a streaming channel
  primitive, `View`-level hidden-until-ready, WebView2 suspend/resume, static
  asset caching outside HTML templates, and hard nanosecond CI thresholds.

## 0. What this document is, and what it is not

This is a **phased performance retrofit plan** for **appkit**, the pure-Go
WebView package in this repository. It distills a source performance report
about a Go WebView retrofit into concrete, mechanism-level work items mapped to
appkit's actual code. The report's central claim is that the big wins are
**structural, not micro-optimizational**: do not bundle an engine, keep large
data out of the JSON IPC path, match the transport primitive to the payload
shape, and treat window count as the memory lever. appkit already inherits the
structural wins (system WebView via `purego`, no bundled engine, no cgo on
desktop), so this plan focuses on **not adding overhead on top of the WebView**
and on **controlling payload shape and window/WebView lifecycle**.

It is deliberately scoped to **reasonable wins**: measurable, low-risk changes
that respect appkit's existing contracts (declarative `App`/`View`, the
kind-dispatched binding surface, the uniform `app://` origin, per-platform
engines, no cgo except the Android JNI bridge). It explicitly does **not**
rewrite the bridge into a new architecture, and it defers work whose cost
exceeds its likely benefit for a single-window Go app.

---

## 1. Grounding: appkit's current performance posture

Before changing anything, the implementing agent must know what is already true,
so no prior optimization is re-implemented and no standing contract is broken.

### 1.1 What appkit already does right (keep intact)

| appkit mechanism | Where | Why it already matters |
|---|---|---|
| System WebView through `purego`, no cgo on desktop | `lib_{unix,darwin,windows}.go` | inherits OS WebView memory floor + update cadence; cross-compiles |
| Kind-dispatched bindings, no reflection walking | `bind_core.go newBinding/wrapBinding/planBindings` | tiny JS bridge, no generic `invoke(method)` dispatch |
| Single reusable serial worker for page→Go calls | `bind_core.go workQueue` | no goroutine/channel per call; FIFO order preserved |
| `json.RawMessage` params passed straight through | `bind_core.go wrapBinding`, engines `onMessage` | no `string(params)` copy + re-parse |
| Parsed `html/template` cache keyed by source bytes | `app_content.go parsedTemplate/htmlTemplateCache` | page templates not re-parsed per load |
| Loopback responses via `net.Buffers` + `strconv` headers | `app_loopback.go writeResponse` | no per-response `fmt`/copy |
| `BindBatch` for batched binding install | `bind_core.go`, engines | N bindings install in one script |
| One-way events (no response round-trip) | `bind_events.go`, `bind_bridge.go` | push instead of poll is already the primitive |

### 1.2 The gaps this plan closes (mapped to the report's six phases)

| Report phase / theme | appkit gap | Plan phase |
|---|---|---|
| Payload-appropriate transport; no JSON-array-of-numbers | `[]byte` returns marshal to a JSON array of numbers; result JSON is encoded twice per reply (`callBinding` → `replyScript`/`jsonQuote` → page `JSON.parse`) | 1 |
| Minimize round-trips; push over poll; batch replies | one `Eval("…onReply…")` per call, no reply coalescing | 2 |
| Startup: defer Go work; hidden-then-show | `App.start` decodes/writes the app icon and scales the tray icon synchronously before the first window exists | 3 |
| Memory: window lifecycle; WebKitGTK process caps; renderer priority | no WebKitGTK cache model / memory-pressure settings; no Android `setRendererPriorityPolicy` / `onRenderProcessGone`; `View.Close` vs `Hide` policy is undocumented | 4 |
| Rendering: preserve accelerated compositing; GPU-aware env | no GPU detection; no WebKitGTK cache-model choice; Android hardware-acceleration not explicitly asserted | 5 |
| Verification: benchmarks + regression gates | no IPC/startup/render benchmarks; no perf gate in CI | 6 |

### 1.3 Non-negotiables inherited from `AGENTS.md`

Every phase must respect these, or it is a regression:

1. No cgo except the Android JNI bridge; desktop must cross-build `CGO_ENABLED=0`.
2. New root `*.go` files carry an `app_` / `lib_` / `bind_` / `view_` prefix;
   package doc lives on `app_core.go`.
3. Full build matrix (`make cross cross-bsd cross-android cmd-build`) stays green.
4. `App`/`View` stay declarative; settings snapshot on first method call.
5. Bindings remain kind-dispatched; no struct walking, no `bind:"…"` tags.
6. Uniform `app://` origin and COOP/COEP/CORP stay intact.
7. GUI tests self-skip without a display/engine and are `-short`-skippable.
8. `go test ./...` and `go test -short ./...` stay green.

### 1.4 Additional findings from this codebase review

Beyond the source report, a direct review of appkit's code surfaces four
appkit-specific opportunities the plan folds in:

- **A. Defer engine initialization (highest-value startup win).**
  `App.begin()` (`app_core.go`) runs `ensureInit()` on the *first call to any*
  `App` method — including `Backend()`, `Copy()`, `Paste()`, `Notify()`,
  `Open()`, `Reveal()`. On Linux `ensureInit` dlopens glib/gobject/GTK/WebKitGTK/
  JSC and registers dozens of symbols; on macOS it dlopens Cocoa + WebKit. A
  clipboard read before any window therefore pays the full engine-load cost.
  Split runtime init from engine init so `ensureInit` runs only when the first
  view is created (`newView`), keeping a cheap path for the non-window services.
- **B. Linux asset serving copies every response body.** `lib_unix.go schemeCB`
  feeds the scheme response through `g_memory_input_stream_new_from_data` after
  a `g_memdup2`/`g_memdup` copy. Use `g_bytes_new` +
  `g_memory_input_stream_new_from_bytes` (or `g_bytes_new_static`) to hand the
  existing bytes to GLib without copying, removing a full-body copy per
  `app://` asset request.
- **C. Android asset loader allocates a `HashMap` per request.**
  `AppkitPathHandler.handle` builds the isolation headers map on every request;
  only `Content-Security-Policy` varies. Hoist the constant headers into a
  `static final` map and add CSP when present.
- **D. Non-HTML assets are re-read from `fs.FS` on every request.** Only HTML
  templates are cached (`app_content.go`). A size+mtime-keyed cache for static
  assets would help read-only `embed.FS` bundles but is unsound for dynamic
  `fs.FS` (dev servers); **defer** unless an opt-in is warranted.

---

## 2. Performance contract (the end state)

- **IPC**: no JSON array-of-numbers for binary payloads; one round-trip per
  user-meaningful operation; push events instead of polling; streaming primitives
  available for high-frequency data.
- **Startup**: first meaningful paint at the platform WebView-spawn floor plus a
  minimal Go-side budget; no Go-side icon/decode work before the window exists.
- **Memory**: window-count-proportional, with an explicit lifecycle policy and a
  capped WebKitGTK web process.
- **Rendering**: hardware-accelerated compositing preserved on every platform;
  workarounds minimal and evidence-based, never a blanket CPU-compositing flag.

---

## 3. Measurement first (Phase 0 — no code, only instrumentation)

The report's dominant lesson is *measure before changing*. Before any Phase 1–6
work, land the harness that makes each later phase provable.

**0.1 IPC micro-benchmarks** (`bind_bench_test.go`, `go test -bench`):

```go
// benchmarks in package appkit (linux) — all headless, no display needed
func BenchmarkWrapBindingCall(b *testing.B)   // 1-arg call through wrapBinding+callBinding
func BenchmarkCallBindingReplyScript(b *testing.B) // json.Marshal + replyScript + jsonQuote
func BenchmarkWorkQueueDrain(b *testing.B)    // 10k tasks through workQueue
func BenchmarkContentServe(b *testing.B)      // fsContentFunc on a small FS (HTML+CSS)
```

Record current numbers in the plan (baseline) before optimizing; every Phase 1/2
change must move a benchmark in the right direction.

**0.2 JS bridge micro-benchmark** (`bind_bridge_test.go`, Node harness):
measure `generateId`, `_call` envelope build + `JSON.stringify`, `onReply`
`JSON.parse` path, and the events `fire` loop for 100/1000 listeners.

**0.3 Startup breakdown** (manual, documented in `PLAN`-notes or a
`bench/STARTUP.md`): `process start → ensureInit (dlopen + symbol registration)
→ App.start (icon decode/write, tray scale) → newView → first paint → first IPC
response`, per desktop platform. The WebView-creation component is the floor;
Go-side work is the budget to shrink in Phase 3.

**0.4 Memory soak** (manual; document in `bench/MEMORY.md`): sample private
memory by process role (main, WebContent/renderer per window, GPU, network)
with a fixed window count over 30+ minutes. Flat = pass; growth = investigate.

**0.5 Rendering phase benchmark** (documented manual procedure): scroll /
repaint / composite separately on WebKitGTK; record p50/p95 and dropped frames
before and after Phase 5 changes.

**Acceptance criterion:** `go test -bench` and the Node micro-bench run on a
clean checkout; baseline numbers are recorded in the plan notes.

---

## 4. Phase 1 — Eliminate per-call overhead (payload-appropriate transport)

**Goal.** Make every binding call as cheap as its payload permits, and stop
serializing bytes that are already bytes.

**Threat.** Two concrete inefficiencies exist today:

1. `[]byte` return values go through `json.Marshal` in `callBinding`
   (`bind_bridge.go`), producing a **JSON array of numbers** — the exact
   anti-pattern the report calls out (1 byte → `"255"` + comma on the wire).
2. Every reply is **encoded twice**: `callBinding` marshals the result to a JSON
   string, then `replyScript`/`jsonQuote` re-escapes that string to embed it as
   a JS string literal, then the page's `onReply` runs `JSON.parse` on it again.

**Actions.**

1. **Eliminate the double encode for the normal JSON path.** `onReply(id,
   status, result)` on the page currently expects a JSON *string* and parses it.
   Change `replyScript` (or add a parallel builder) to emit the marshaled result
   as a **raw JS expression** instead of a re-escaped string, and change
   `onReply` to use it directly without `JSON.parse`. JSON object/array/number/
   boolean/`null` literals are valid JS expressions; strings are already quoted
   by `json.Marshal`. Do **not** change the wire format of the request side.
   - Files: `bind_bridge.go` (`replyScript`, the JS `onReply`), plus the four
     engines' `resolve` call sites (all currently identical).
   - Guard: keep the old `JSON.parse` path for any result the raw-expression
     path cannot represent, and keep the JS bridge tests
     (`TestBridgeScriptsBehavior`, `TestGeneratedScriptsParse`) green.
   - Expected effect: one less `json.Marshal` + `jsonQuote` on Go, one less
     `JSON.parse` on the page, per call.

2. **Add a raw byte response path for `[]byte`/`[]byte`-shaped returns.**
   Introduce a marker type so a bound function can opt out of JSON serialization
   and deliver bytes as an `ArrayBuffer`-backed response instead of a JSON
   array:
   - Desktop: extend the bridge envelope with a `binary` variant that transports
     the byte length + bytes (base64-free) through the existing native message
     channel, and reconstructs an `ArrayBuffer`/`Uint8Array` on the page via
     `onReply`.
   - Android: prefer a `JavascriptInterface` path that returns a `byte[]`, or a
     `WebMessage` with an `ArrayBuffer` when available; do **not** round-trip
     bytes through `JSON.stringify` on the JS side.
   - **Reasonable-win boundary:** implement the marker + `ArrayBuffer` path only
     if a real app payload ≥ ~100 KB exists; otherwise ship Phase 1 item 1 and a
     documented "how to stream bytes" note. Do not build a general
     MessagePack/Protobuf codec — the report's own data shows binary-inside-JSON
     is *slower* than JSON.

3. **Document the payload decision tree** in `README.md` (bindings section):
   small request/response → normal binding; broadcast → events; high-frequency /
   long-running → a stream primitive (Phase 2); binary ≥ 100 KB → raw bytes.

**Acceptance criteria.**
- `BenchmarkCallBindingReplyScript` and the Node `onReply` micro-bench improve
  after item 1 with all existing JS bridge tests green.
- A 10 MB `[]byte` return (if implemented) arrives as an `ArrayBuffer`, never a
  JSON array of numbers; a latency benchmark shows the gap.
- No MessagePack/Protobuf dependency is introduced.

---

## 5. Phase 2 — Minimize round-trips (batch, combine, push)

**Goal.** Cut the number of process-boundary crossings, which dominate cost more
than payload size.

**Threat.** The bridge is fine-grained: every page→Go call produces exactly one
Go→page `Eval("…onReply…")`. A burst of N calls therefore pays N `Eval`
round-trips even though replies are tiny and independent. Polling loops (in
user apps and, historically, the demo self-test) wake both sides on an interval.

**Actions.**

1. **Coalesce replies into one `Eval` per tick.** Replace the per-call
   `w.resolve(...)` → `Eval` with a small per-view reply buffer flushed on the
   next event-loop turn (or when the buffer crosses a size threshold): many
   `onReply` calls are concatenated into one script per flush, preserving order
   and id→promise mapping. This is local to the four engines' `resolve` (or a
   shared helper added to `bind_bridge.go`).
   - Guard: keep ordering and the settle-once semantics in `onReply`; flush
     immediately when a single reply is large or when a binding awaited
     synchronously needs its result (to avoid adding a tick of latency to
     request/response in the common case).
   - Expected effect: burst of N calls → 1 `Eval` instead of N; measurable in a
     new `BenchmarkReplyCoalescing`.

2. **Keep `BindBatch` as the install primitive and document batching for data.**
   No code change needed: `BindBatch` already installs many bindings in one
   script. Add README guidance: combine related fetches into one bound function
   returning a struct, and batch per-item operations into slice-in/slice-out
   functions rather than N calls.

3. **Replace polling with push in the demo and docs.** Audit `demo/assets/app.js`
   for `setInterval` polling of Go state and replace with events (`view.Emit`
   / `events.on`) where state can change server-side; keep polling only where it
   is the honest primitive (e.g. clipboard availability). Document the
   `emit`/`listen` pattern as the recommended replacement.

4. **Remove the per-asset copy on Linux and per-request map on Android.**
   Findings B and C: switch the WebKitGTK scheme handler to
   `g_bytes_new` + `g_memory_input_stream_new_from_bytes`, and hoist the
   constant Android asset headers into a static map. Both reduce steady-state
   allocation during page load.

5. **Streaming primitive (deferred; investigate, then decide).** The report maps
   "long-running / > ~100 msg/s" to a channel/stream primitive. appkit's events
   are one-way and stateless, which covers broadcast but not pull-based
   progress/backpressure. **Do not build this now**; record the requirement and
   the shape (an id-tagged stream the page can subscribe to and cancel) in a
   follow-up. If a concrete appkit user needs progress/cancellation, implement
   the minimal version then.

**Acceptance criteria.**
- A benchmark shows N replies flush in ≤ ceil(N / threshold) `Eval` calls with
  no reordering and no added latency for single awaited calls.
- No `setInterval` polling of Go state remains in `demo/` hot paths.
- README documents "commands ask, events broadcast" and the batching guidance.

---

## 6. Phase 3 — Startup (defer, and do not recreate)

**Goal.** First meaningful paint at the platform WebView-spawn floor plus a
minimal Go budget.

**Threat.** `App.start` (`app_core.go`) runs synchronously on the first method
call and does real work before any window exists: `setAppIcon` decodes the PNG
and, on Linux, writes the hicolor icon files + `.desktop` icon entries; a tray
configured at startup also runs `scaleIconPNG`. On a cold start this sits on the
critical path to first paint.

**Actions.**

1. **Defer engine initialization to first `Show` (finding A).** Split
   `ensureInit` out of `App.begin`'s synchronous path so non-window services
   (`Copy`, `Paste`, `Notify`, `Open`, `Reveal`, `Backend`) do not dlopen and
   register the entire GTK/WebKit (or Cocoa/WebKit) stack. Engine init moves to
   `newView`; a lightweight runtime init remains for the rest. Guard the change
   with the existing `App.Backend()`/`ensureInit` tests so error semantics are
   preserved.

2. **Defer icon installation off the critical path.** Move `setAppIcon` (and
   `scaleIconPNG` for the tray) out of `App.start`'s synchronous `startOnce`
   into a best-effort goroutine launched after the first `Show` succeeds (or
   after the first view's `Ready`), keeping the tray install still correct by
   deferring `tray.Set` accordingly. Keep errors non-fatal (icon install is
   best-effort today).
   - Files: `app_core.go` (`start`), `app_icon.go`, `app_unix.go` (icon file
     writing), `app_darwin.go`/`app_windows.go` if they do icon work.
   - Guard: single-instance claim (`claimPrimaryInstance`) and engine init
     (`ensureInit`) must remain synchronous; only the *cosmetic* icon work moves.

3. **Add an opt-in hidden-then-show window pattern.** Add a `View.Hidden`
   (or `View.ShowOnReady`) config that creates the window without mapping it
   and shows it when the page reports ready (or `View.Ready` fires). This
   avoids the white flash and makes the first paint the real first paint.
   - Files: `view_core.go` (`View`), each engine's `newView`/`showWindow` (respect
     the flag), `markReady` to reveal.
   - Reasonable-win boundary: implement only if the flag maps cleanly onto all
     four engines; otherwise document the "create → show on `Ready`" recipe in
     README and defer the flag.

4. **Do not recreate WebViews on reopen.** Document the trade-off: keep hot
   windows resident (`Hide`), destroy cold ones (`Close`), never recreate a
   window in a hot loop. This pairs with Phase 4's lifecycle policy.

5. **Record the startup floor.** Extend the Phase 0 startup breakdown so the
   WebView-creation component and any remaining Go-side work are separately
   visible; add it to `bench/STARTUP.md`.

**Acceptance criteria.**
- Startup profile shows no icon decode/write inside the `Show → first paint`
  window on Linux; total Go-side work before window creation is O(1).
- Hidden-then-show (if implemented) is covered by a self-skipping GUI test that
  asserts no visible window until `Ready`, then exactly one show.

---

## 7. Phase 4 — Memory (window lifecycle and WebView-side discipline)

**Goal.** Memory proportional to resident window count, with an explicit policy
for reclaiming GPU/renderer memory and a capped WebKitGTK process.

**Threat.** The report's core finding: memory follows the *number of resident
WebViews*, and hiding returns nothing while destroying returns the GPU increment
(~40%+ of per-window memory on some platforms). appkit exposes `Close`
(destroys) and `Hide` (keeps), but the choice is undocumented, WebKitGTK has no
cache-model or memory-pressure configuration, and Android has no renderer
priority policy.

**Actions.**

1. **Document and enforce a window lifecycle policy** (README + demo):
   - main window → keep alive (`Hide`/`Show`);
   - settings/dialogs → `Close()` (destroy) on close, recreate on open;
   - must-reopen-instantly → `Hide` + pause timers/animations;
   - sub-views → SPA route inside one window.
   Apply it in `demo` where multiple windows exist (the demo is single-window;
   document for users instead).

2. **WebKitGTK cache model.** Set `webkit_web_context_set_cache_model(ctx,
   WEBKIT_CACHE_MODEL_DOCUMENT_VIEWER)` for appkit apps (no browsing UI) unless
   the app opts into `WEB_BROWSER`. This lowers cache memory materially for the
   common case.
   - Files: `lib_unix.go registerSchemes` (where the web context is already
     fetched) or `ensureInit`; add an `App` config knob only if a real browsing
     use case appears (defer the knob; default to DOCUMENT_VIEWER).

3. **WebKitGTK memory pressure settings.** Configure
   `WebKitMemoryPressureSettings` (`webkit_website_data_manager_set_memory_pressure_settings`,
   WebKitGTK ≥ 2.34) with a memory limit + kill threshold so a runaway page is
   killed instead of driving the host to OOM. Default the limit conservatively
   (e.g. 512 MB) and make it overridable later.
   - Files: `lib_unix.go` (register the symbols with `purego`, call with the
     data manager for the web context).

4. **Windows: WebView2 suspend/resume for hidden windows.** Where the runtime
   exposes it, suspend a hidden view's script/rendering and resume on `Show`,
   as a complement to (not a substitute for) destroying cold windows. Do not
   disable the GPU path; suspend only affects the renderer.
   - Files: `lib_windows.go` (`Show`/`Hide`), gated on the interface being
     available at runtime.

5. **Android: renderer priority + crash handling.** Set
   `WebView.setRendererPriorityPolicy(RENDERER_PRIORITY_BOUND, true)`
   (waive when not visible) and implement `WebViewClient.onRenderProcessGone`
   to recreate/destroy gracefully — the report warns that waiving visibility
   without `onRenderProcessGone` makes the system kill renderers more
   aggressively than the app expects.
   - Files: `android/template/.../MainActivity.java` (WebViewClient), guarded by
     API level.

6. **CSS compositor audit.** Verify `demo/assets/app.css` has no `backdrop-filter`
   on the root / `will-change` / `translateZ(0)` per-element (the report's
   WebKitWebProcess-growth trigger). Add a README troubleshooting note and, if
   any appear later, scope them to the smallest element and remove `will-change`
   after animation ends.

**Acceptance criteria.**
- README documents the lifecycle policy; `Close` vs `Hide` semantics are
  explicit.
- WebKitGTK cache model is `DOCUMENT_VIEWER` by default; memory-pressure
  settings are applied (verified by a unit test that the symbols resolve and are
  called, self-skipping when the runtime predates 2.34).
- Android `onRenderProcessGone` + priority policy are present in the rendered
  template (asserted in `android/build_test.go`).
- Memory soak (Phase 0.4) is flat at fixed window count; closing a cold window
  returns its memory.

---

## 8. Phase 5 — Rendering (preserve accelerated compositing)

**Goal.** The GPU compositing path stays active on every platform; workarounds
are minimal and evidence-based.

**Threat.** The report's highest-severity rendering finding is Linux: disabling
the WebKitGTK DMABuf renderer (a common NVIDIA crash workaround) drops
compositing to the CPU at ~13× cost. The correct fix is the narrower
`__NV_DISABLE_EXPLICIT_SYNC=1`, which fixes the same crash while keeping
hardware acceleration. appkit currently does **not** set the blanket workaround
in code (good) and must avoid regressing that, while helping users pick the
right profile and ensuring Android asserts hardware acceleration.

**Actions.**

1. **GPU-aware Linux env profile.** Add a small startup helper (in `lib_unix.go`
   or `app_unix.go`) that:
   - leaves the environment alone on AMD/Intel;
   - sets `__NV_DISABLE_EXPLICIT_SYNC=1` when the driver is NVIDIA (detected via
     the same mechanisms already used to detect `wayland`/`x11`, e.g.
     `glxinfo`-free heuristics or `lspci`-free best effort);
   - **never** sets `WEBKIT_DISABLE_DMABUF_RENDERER=1` or
     `WEBKIT_DISABLE_COMPOSITING_MODE=1` as a blanket fix (those remain
     explicitly documented as "only if you must, and only after measuring").
   - Provide `APPKIT_GPU_PROFILE` / an env override so a user can force a profile.
   - Keep the existing `JSC_useSharedArrayBuffer` handling untouched.
   - Reasonable-win boundary: detection may be a thin wrapper over documented
     env guidance if a reliable driver probe is not available cross-distro;
     record the decision in the plan notes.

2. **Diagnostic for composite collapse.** Document (README Troubleshooting) the
   three-phase test (scroll / repaint / composite) and the symptom "only
   composite is slow ⇒ compositor on CPU ⇒ check the DMABuf/NVIDIA profile", so
   users stop profiling the frontend for a backend problem.

3. **Android hardware acceleration asserted.** Ensure the generated manifest has
   `android:hardwareAccelerated="true"` (add if missing), and (where animating
   GPU-bound content) set `WebView.setLayerType(View.LAYER_TYPE_HARDWARE, null)`
   and `WebSettings.setRenderPriority(RENDER_PRIORITY_HIGH)` in
   `MainActivity.java`. Keep CSS animations on `transform`/`opacity`.
   - Files: `android/template/.../AndroidManifest.xml`, `MainActivity.java`,
     with assertions in `android/build_test.go`.

4. **Demo renders accelerated.** Verify the demo's chrome/transitions use
   `transform`/`opacity` (not `top`/`left`/`width`) so the accelerated path
   applies; fix only if a transition violates this.

**Acceptance criteria.**
- No code path sets the CPU-compositing workarounds as a blanket default; the
  NVIDIA profile sets the narrow flag only.
- Android manifest asserts hardware acceleration; renderer priority is `HIGH`;
  template tests assert both.
- Rendering phase benchmark (Phase 0.5) shows the composite phase at frame
  budget with acceleration on.

---

## 9. Phase 6 — Verification (benchmarks, profiles, regression gates)

**Goal.** Performance is measured continuously; regressions are caught before
release.

**Actions.**

1. **CI benchmark smoke.** Add a `make bench` target and a CI step (or a manual
   gate) that runs `go test -bench . -benchtime=1x` on the IPC benchmarks so a
   catastrophic slowdown fails loudly. Store baselines in the plan notes; do not
   turn nanosecond variance into a hard CI failure (use loose bounds or a
   dedicated `--perf` job).

2. **Startup/memory/render procedures.** Keep `bench/STARTUP.md`,
   `bench/MEMORY.md`, and a render procedure in the README Troubleshooting
   section; CI cannot run GUI perf reliably, so these are documented manual
   gates for releases.

3. **Release gates (documented, not enforced).** Before tagging a release, a
   human runs: IPC benchmark suite, startup breakdown, memory soak (fixed window
   count), and the render phase benchmark. Any composite collapse or
   JSON-array-of-numbers binary return is a release blocker.

4. **Extend the demo self-test** with one cheap, deterministic perf *smoke* check
   (e.g. N bridge calls complete within a generous wall-clock bound) so the GUI
   CI job catches gross bridge regressions without being flaky.

**Acceptance criteria.**
- `make bench` runs on CI; benchmarks exist for the Phase 1/2 paths.
- The manual release-gate checklist is recorded in this plan / README.

---

## 10. Backend hook map (single reference table)

| Work | WebKitGTK `lib_unix.go` | WKWebView `lib_darwin.go` | WebView2 `lib_windows.go` | Android `lib_android.go` + template |
|---|---|---|---|---|
| Reply encode (Phase 1) | `resolve` + `replyScript` | same | same | `resolve` |
| Raw `ArrayBuffer` returns (Phase 1) | message channel + JS `onReply` | message handler + JS | `postMessage` + JS | `JavascriptInterface` byte[] / `WebMessage` |
| Reply coalescing (Phase 2) | shared reply buffer | shared | shared | shared |
| Deferred icon (Phase 3) | `App.start` + `app_unix.go` | `App.start` | `App.start` | n/a |
| Hidden-then-show (Phase 3) | `showWindow` | `makeKeyAndOrderFront` | `showWindow` | `onPageFinished` |
| Cache model (Phase 4) | `webkit_web_context_set_cache_model` | n/a | n/a | n/a |
| Memory pressure (Phase 4) | `webkit_website_data_manager_set_memory_pressure_settings` | n/a | n/a | n/a |
| Suspend hidden (Phase 4) | n/a | n/a | `TrySuspend`/`Resume` if present | n/a |
| Renderer priority (Phase 4) | n/a | n/a | n/a | `setRendererPriorityPolicy` + `onRenderProcessGone` |
| GPU profile (Phase 5) | `__NV_DISABLE_EXPLICIT_SYNC=1` on NVIDIA | n/a | n/a | n/a |
| Hardware accel (Phase 5) | (already default) | (already default) | (already default) | manifest + `LAYER_TYPE_HARDWARE` + `setRenderPriority(HIGH)` |

---

## 11. New files and tests (summary)

New (respecting the root-prefix rule; benchmarks live in `*_test.go`):
- `bind_bench_test.go` — IPC/queue/serve benchmarks.
- `bench/STARTUP.md`, `bench/MEMORY.md` — documented manual procedures.

Modified (indicative; final diff may be narrower):
- `bind_bridge.go` — `replyScript` raw-expression path, `onReply` JS, reply
  coalescing helper, optional binary marker type.
- `bind_core.go` / engines `onMessage`/`resolve` — reply buffer wiring; keep
  `callBinding` unchanged where possible.
- `app_core.go` — defer `setAppIcon`/`scaleIconPNG` out of `start`.
- `view_core.go` — optional hidden-then-show flag + `markReady` reveal.
- `lib_unix.go` — cache model, memory-pressure settings, GPU profile helper.
- `lib_windows.go` — suspend/resume for hidden views (feature-gated).
- `lib_android.go` / `android/template/.../MainActivity.java` /
  `AndroidManifest.xml` — renderer priority, `onRenderProcessGone`, hardware
  acceleration, `setRenderPriority`.
- `demo/assets/app.js`, `demo/assets/app.css` — polling audit, transform/opacity
  audit.
- `README.md` — payload decision tree, lifecycle policy, troubleshooting
  (composite-collapse diagnostic, GPU profile, cache model).
- `AGENTS.md` — note the performance phase as implemented.

Tests/benchmarks:
- `bind_bench_test.go` benchmarks; Node micro-bench in `bind_bridge_test.go`
  or a `testdata/` script; `android/build_test.go` template assertions for
  hardware acceleration + renderer priority; self-skipping GUI smoke checks for
  hidden-then-show.

---

## 12. Explicit scope: do / don't / defer

### 12.1 Will implement (reasonable wins, in order)
1. Kill the double JSON encode per reply (Phase 1 item 1).
2. Coalesce replies into one `Eval` per tick (Phase 2 item 1); remove the
   Linux per-asset copy and Android per-request header map (Phase 2 item 4).
3. Defer engine init to first `Show` and defer icon/tray scaling out of the
   startup path (Phase 3 items 1–2).
4. WebKitGTK `DOCUMENT_VIEWER` cache model + memory-pressure settings (Phase 4).
5. Android renderer priority + `onRenderProcessGone` + explicit hardware
   acceleration (Phase 4/5).
6. Linux GPU-aware env profile with the narrow NVIDIA flag (Phase 5).
7. Benchmarks + documented manual release gates (Phase 6).

### 12.2 Will NOT implement (would violate contracts or add risk)
- Rewriting the kind-dispatched bridge into a reflection-driven typed-command
  layer (AGENTS rule 6).
- A generic MessagePack/Protobuf envelope — the report's own data shows it is
  slower than JSON when wrapped.
- Re-introducing cgo on desktop to "optimize" engine calls (rule 1).
- A blanket `WEBKIT_DISABLE_DMABUF_RENDERER=1` default (Phase 5 forbids it).

### 12.3 Defer (needs a real use case or is too costly now)
- Raw `ArrayBuffer` binary return path (Phase 1 item 2) — ship the encode fix
  and docs first; implement only when a ≥ 100 KB payload exists.
- Streaming channel primitive with backpressure/cancellation (Phase 2 item 4).
- Hidden-then-show `View` flag (Phase 3 item 2) — only if it maps cleanly to all
  four engines; otherwise document the recipe.
- WebView2 suspend/resume (Phase 4 item 4) — gate on a demonstrated need and
  runtime availability.
- Hard nanosecond CI perf gates — use loose `benchtime=1x` smoke instead.

---

## 13. Implementation order & rollback

| Phase | Effort | Risk | Rollback |
|---|---|---|---|
| 0 Measurement | S–M | Low | docs/benchmarks only |
| 1 Encode path | S | Low | revert `replyScript`/`onReply`; JS tests gate it |
| 2 Reply coalescing | M | Med (ordering/latency) | revert helper; ordering test guards |
| 3 Deferred icon | S | Low | move `setAppIcon` back; icons best-effort |
| 4 Memory | M | Med (native calls per backend) | per-file; feature-gated symbol resolution |
| 5 Rendering | S–M | Low–Med (env on NVIDIA only) | remove helper; docs-only fallback |
| 6 Verification | S | Low | benchmarks + docs |

Recommended order is 0→6; each phase lands green on
`gofmt / go vet / golangci-lint / go test -short ./... / make cross cross-bsd
cross-android cmd-build cmd-vet cmd-test` before the next begins, with one
descriptive commit per phase.

---

## 14. Definition of done (whole retrofit)

- `go test -bench` and the Node micro-bench exist and run; baselines recorded.
- No `[]byte` binding returns a JSON array of numbers; the normal JSON reply is
  not double-encoded; JS bridge tests stay green.
- Replies coalesce with preserved order and no added latency for single calls.
- Startup profile shows no icon decode/write before first paint.
- WebKitGTK cache model is `DOCUMENT_VIEWER`; memory-pressure settings applied;
  Android renderer priority + `onRenderProcessGone` + hardware acceleration are
  present and template-tested.
- No CPU-compositing blanket workaround; NVIDIA gets the narrow flag only.
- README/AGENTS document the payload decision tree, window lifecycle policy,
  GPU profile, and composite-collapse diagnostic.
- All phases keep the full build matrix and `go test ./...` / `go test -short ./...`
  green.
