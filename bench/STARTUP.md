# Startup measurement (manual procedure)

CI runs unit/JS benchmarks, but first-paint timing is a platform measurement.
Use this procedure to check that startup stays dominated by the platform
WebView spawn (the floor) and not by Go-side work.

## What is already deferred

- `App.begin()` no longer loads the engine. `ensureInit()` runs on the first
  `App.Show` (via `App.start`), so `Copy`, `Paste`, `Notify`, `Open`, `Reveal`
  and `Notify` do not pay the GTK/WebKit (or Cocoa/WebKit) dlopen cost.
- `App.start` no longer decodes the app icon or scales the tray icon. Both run
  on a background goroutine after the first view is wired (`startIcons`), with
  the native `setAppIcon` call dispatched to the view's UI loop.
- `App.Wait` only wakes the UI loop when it is actually pumping.

## Procedure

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
compositor init — typically ~100–200 ms on macOS and Linux GTK). `t1-t0` and
the Go part of `t2-t1` should be sub-millisecond; if they grow, treat it as a
regression.

Run on each desktop platform in release mode (`-ldflags="-s -w"`); Android
startup timing needs `adb shell am start -W` plus logcat timestamps.

## Baseline: Go-side IPC benchmarks

Measured on Linux/amd64 (i5-8250U, Go 1.27.5) with
`go test -short -run '^$' -bench . -benchtime=200ms -benchmem .`:

| Benchmark | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| `BenchmarkWrapBindingCall` | 3070 | 208 | 10 |
| `BenchmarkCallBindingReplyScript` | 5873 | 793 | 26 |
| `BenchmarkWorkQueueDrain` (64 tasks) | 5324 | 2310 | 11 |
| `BenchmarkReplyQueueBatch` (32 replies) | 3225 | 5360 | 8 |
| `BenchmarkContentServe/html-template` | 6736 | 896 | 24 |
| `BenchmarkContentServe/css` | 1003 | 320 | 6 |

Node bridge micro-benchmark (`go test -run TestBridgeJSMicroBench -v .`):
`call` ≈ 14 µs/op and `onReply` ≈ 0.5 µs/op (call includes `crypto.getRandomValues`
plus `JSON.stringify`; reply uses the raw-JSON fast path, no `JSON.parse`).
