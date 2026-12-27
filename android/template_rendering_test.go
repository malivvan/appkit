package android

import (
	"strings"
	"testing"
)

func readMainActivityTemplate(t *testing.T) string {
	t.Helper()
	data, err := templateFS.ReadFile("template/app/src/main/java/com/malivvan/appkit/MainActivity.java")
	if err != nil {
		t.Fatalf("read MainActivity.java: %v", err)
	}
	return string(data)
}

// TestMainActivityUsesStandardLayoutAlgorithm guards desktop rendering parity:
// Android WebView defaults to NARROW_COLUMNS, which reflows page text, while
// the desktop engines use the standard layout algorithm.
func TestMainActivityUsesStandardLayoutAlgorithm(t *testing.T) {
	src := readMainActivityTemplate(t)
	if !strings.Contains(src, "settings.setLayoutAlgorithm(WebSettings.LayoutAlgorithm.NORMAL)") {
		t.Fatal("MainActivity must set WebSettings.LayoutAlgorithm.NORMAL to match desktop layout")
	}
}

// TestMainActivityPinsTextZoom guards desktop rendering parity: Android WebView
// applies the system font scale to text unless the embedder calls setTextZoom,
// while desktop renders text at its authored size.
func TestMainActivityPinsTextZoom(t *testing.T) {
	src := readMainActivityTemplate(t)
	if !strings.Contains(src, "settings.setTextZoom(100)") {
		t.Fatal("MainActivity must pin WebSettings text zoom to 100% to match desktop text rendering")
	}
}
