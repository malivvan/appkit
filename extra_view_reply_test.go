//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"testing"
	"time"
)

func TestReplyLoopAndBindCoverage(t *testing.T) {
	syncIdleStub(t)
	w := &webview{webview: 0, bindings: map[string]binding{}}
	if err := w.Bind("fn", func() string { return "ok" }); err != nil {
		t.Fatalf("webview.Bind: %v", err)
	}
	w.replyWake = make(chan struct{}, 1)
	w.replyDone = make(chan struct{})
	go w.replyLoop()
	w.resolve("req-1", 0, `"ok"`)
	w.resolve("req-2", -1, `"err"`)
	time.Sleep(20 * time.Millisecond)
	w.stopReplies()
	w.stopReplies() // idempotent
}

func TestShowInitialViewRejectsBadSecurity(t *testing.T) {
	a := &App{Security: Security{MinWebViewVersion: "not-a-version"}}
	if err := a.Show(&View{URL: "app://app/index.html"}); err == nil {
		t.Fatal("Show with an invalid MinWebViewVersion should fail")
	}
	if err := (&App{}).Show(nil); err == nil {
		t.Fatal("Show(nil) should fail")
	}
}
