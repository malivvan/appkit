# Memory measurement (manual procedure)

Memory in a WebView app is dominated by the platform WebView processes and
scales with the number of resident WebViews, not with idle time. Use this
procedure for release checks and after changing window lifecycle handling.

## What appkit configures now

- **Window lifecycle**: `View.Close()` destroys the WebView (reclaiming its
  renderer and GPU memory); `View.Hide()` keeps it alive. Use `Close()` for
  infrequently used windows (see the lifecycle policy in README).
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

## Procedure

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

## Baseline approach

Compare windows with the same WebView count across builds; a regression is a
higher per-window increment or a non-flat curve over the soak window. The
WebKitGTK web-process cap and cache model should keep idle Linux memory below
the pre-optimization default (`WEB_BROWSER` cache model, no pressure limit).
