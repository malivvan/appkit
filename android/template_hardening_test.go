package android

import (
	"strings"
	"testing"
)

// TestDocumentStartScriptIsAppOriginOnly guards S1: the runtime script carries
// the per-view session token, so it must never be injected into cross-origin
// subframes. The Android template must restrict document-start injection to the
// app origin rather than using the "*" catch-all.
func TestDocumentStartScriptIsAppOriginOnly(t *testing.T) {
	data, err := templateFS.ReadFile("template/app/src/main/java/com/malivvan/appkit/MainActivity.java")
	if err != nil {
		t.Fatalf("read MainActivity.java: %v", err)
	}
	src := string(data)
	if strings.Contains(src, `Collections.singleton("*")`) {
		t.Fatal(`document-start script must not be injected on all origins (Collections.singleton("*"))`)
	}
	if !strings.Contains(src, "Collections.singleton(ASSET_SCHEME + \"://\" + ASSET_HOST)") {
		t.Fatal("document-start script should be restricted to the app origin")
	}
}
