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

// TestMainActivityMatchesDesktopFontMetrics guards desktop rendering parity:
// Android WebView clamps fonts to an 8px minimum; desktop engines have no such
// floor and use 16px standard / 13px monospace defaults.
func TestMainActivityMatchesDesktopFontMetrics(t *testing.T) {
	src := readMainActivityTemplate(t)
	for _, want := range []string{
		"settings.setMinimumFontSize(1)",
		"settings.setMinimumLogicalFontSize(1)",
		"settings.setDefaultFontSize(16)",
		"settings.setDefaultFixedFontSize(13)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("MainActivity must call %s to match desktop font metrics", want)
		}
	}
}

// TestMainActivityZoomMatchesDesktop guards desktop rendering parity: Android
// WebView disables built-in zoom (pinch) by default while the desktop backends
// allow zooming, and the on-screen zoom controls are deprecated on Android.
func TestMainActivityZoomMatchesDesktop(t *testing.T) {
	src := readMainActivityTemplate(t)
	for _, want := range []string{
		"settings.setSupportZoom(true)",
		"settings.setBuiltInZoomControls(true)",
		"settings.setDisplayZoomControls(false)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("MainActivity must call %s to match desktop zoom behaviour", want)
		}
	}
}

// TestMainActivityViewportMatchesDesktop guards desktop rendering parity:
// desktop engines ignore the viewport meta tag and never load in overview
// (zoomed-out) mode, so the WebView must lay out at its width in CSS pixels.
func TestMainActivityViewportMatchesDesktop(t *testing.T) {
	src := readMainActivityTemplate(t)
	for _, want := range []string{
		"settings.setUseWideViewPort(false)",
		"settings.setLoadWithOverviewMode(false)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("MainActivity must call %s to match desktop viewport scaling", want)
		}
	}
}

// TestMainActivityDisablesDarkening guards desktop rendering parity: desktop
// renders the authored colours regardless of theme, while Android WebView can
// algorithmically or force-darken pages based on the app's dark theme.
func TestMainActivityDisablesDarkening(t *testing.T) {
	src := readMainActivityTemplate(t)
	for _, want := range []string{
		"settings.setAlgorithmicDarkeningAllowed(false)",
		"settings.setForceDark(WebSettings.FORCE_DARK_OFF)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("MainActivity must call %s to keep page colours matching desktop", want)
		}
	}
}

// TestMainActivityTransparentWebViewBackground guards desktop rendering parity:
// the desktop backends give the web view a transparent surface when frameless,
// while Android's WebView paints an opaque white base background by default.
func TestMainActivityTransparentWebViewBackground(t *testing.T) {
	src := readMainActivityTemplate(t)
	if !strings.Contains(src, "webView.setBackgroundColor(android.graphics.Color.TRANSPARENT)") {
		t.Fatal("MainActivity must give the WebView a transparent background to match desktop surface rendering")
	}
}
