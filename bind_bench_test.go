package appkit

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"testing/fstest"
)

// --- Phase 0/1/2 benchmarks (headless; run with -short -run '^$' -bench .) ---

func BenchmarkWrapBindingCall(b *testing.B) {
	wrapper, err := wrapBinding(func(a, c int) int { return a + c })
	if err != nil {
		b.Fatal(err)
	}
	params := json.RawMessage(`[1,2]`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := wrapper("id", params); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCallBindingReplyScript(b *testing.B) {
	fn, err := wrapBinding(func(a, c int) map[string]any {
		return map[string]any{"sum": a + c, "ok": true}
	})
	if err != nil {
		b.Fatal(err)
	}
	params := json.RawMessage(`[1,2]`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		status, result := callBinding(fn, "id", params)
		if status != 0 {
			b.Fatalf("call failed: %s", result)
		}
		_ = replyScript("id", status, result)
	}
}

func BenchmarkWorkQueueDrain(b *testing.B) {
	var q workQueue
	const tasks = 64
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		done := make(chan struct{})
		for j := 0; j < tasks; j++ {
			q.do(func() {})
		}
		q.do(func() { close(done) })
		<-done
	}
}

func BenchmarkReplyQueueBatch(b *testing.B) {
	const batch = 32
	scripts := make([]string, batch)
	for i := range scripts {
		scripts[i] = replyScript("id", 0, `{"value":42}`)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var q replyQueue
		for _, s := range scripts {
			q.enqueue(s)
		}
		if got := q.drain(); got == "" {
			b.Fatal("empty drain")
		}
	}
}

func BenchmarkContentServe(b *testing.B) {
	fsys := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<!doctype html><h1>{{.Width}}x{{.Height}}</h1>")},
		"app.css":    &fstest.MapFile{Data: []byte("body{margin:0}")},
	}
	view := &View{Width: 800, Height: 600}
	serve := fsContentFunc(fsys, view)
	b.Run("html-template", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if resp := serve(&contentRequest{URL: "app://app/index.html"}); resp == nil {
				b.Fatal("nil response")
			}
		}
	})
	b.Run("css", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if resp := serve(&contentRequest{URL: "app://app/app.css"}); resp == nil {
				b.Fatal("nil response")
			}
		}
	})
}

// --- reply queue and raw-result unit tests -----------------------------------

func TestReplyQueueCoalescesInOrder(t *testing.T) {
	var q replyQueue
	if !q.enqueue("a();") {
		t.Fatal("first enqueue must request a wake")
	}
	if q.enqueue("b();") {
		t.Fatal("second enqueue must not request another wake")
	}
	if q.enqueue("c();") {
		t.Fatal("third enqueue must not request another wake")
	}
	if got := q.drain(); got != "a();b();c();" {
		t.Fatalf("drain = %q, want a();b();c();", got)
	}
	if got := q.drain(); got != "" {
		t.Fatalf("second drain = %q, want empty", got)
	}
	if !q.enqueue("d();") {
		t.Fatal("enqueue after drain must request a wake again")
	}
	if got := q.drain(); got != "d();" {
		t.Fatalf("drain = %q, want d();", got)
	}
}

func TestStopRepliesClosesQueue(t *testing.T) {
	var w webview
	w.stopReplies()
	if w.replies.enqueue("x();") {
		t.Fatal("closed reply queue accepted a reply")
	}
	if js := w.replies.drain(); js != "" {
		t.Fatalf("closed reply queue drained %q", js)
	}
	w.resolve("id", 0, "null") // must not start a loop or panic
}

func TestReplyScriptEmbedsRawJSON(t *testing.T) {
	cases := []struct {
		status int
		result string
		want   string
	}{
		{0, `{"ok":true}`, `window.__webview__.onReply("id1", 0, {"ok":true});`},
		{0, `[1,2,3]`, `window.__webview__.onReply("id1", 0, [1,2,3]);`},
		{0, `"text"`, `window.__webview__.onReply("id1", 0, "text");`},
		{0, `null`, `window.__webview__.onReply("id1", 0, null);`},
		{-1, jsonQuote("boom"), `window.__webview__.onReply("id1", -1, "boom");`},
	}
	for _, tc := range cases {
		if got := replyScript("id1", tc.status, tc.result); got != tc.want {
			t.Errorf("replyScript(%d, %s) = %q, want %q", tc.status, tc.result, got, tc.want)
		}
	}
	if got := replyScript("x", 0, ""); !strings.HasSuffix(got, ", undefined);") {
		t.Errorf("empty result fallback = %q", got)
	}
}

// TestBridgeJSMicroBench measures the page-side bridge hot paths with Node. It
// is a test (not a go benchmark) because it shells out to Node; run it with
// `go test -run TestBridgeJSMicroBench -v .` and skip when node is absent.
func TestBridgeJSMicroBench(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	init := buildInitScript("function(message) {}")
	harness := `
const posts = 0;
global.window = global;
window.crypto = { getRandomValues: function(a) { for (let i = 0; i < a.length; i++) a[i] = (i * 37) & 255; return a; } };
` + init + `
const N = 20000;
for (let i = 0; i < 20000; i++) { window.__webview__.onReply('missing-' + i, 0, null); }
const t0 = process.hrtime.bigint();
for (let i = 0; i < N; i++) { window.__webview__.call('ping', i); }
const t1 = process.hrtime.bigint();
for (let i = 0; i < N; i++) { window.__webview__.onReply('missing-' + i, 0, null); }
const t2 = process.hrtime.bigint();
console.log(JSON.stringify({ callNs: Number(t1 - t0) / N, replyNs: Number(t2 - t1) / N }));
`
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(harness)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node micro-bench failed: %v\n%s", err, out)
	}
	t.Logf("JS bridge micro-bench (ns/op): %s", strings.TrimSpace(string(out)))
}
