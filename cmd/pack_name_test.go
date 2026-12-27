//go:build !android

package main

import (
	"strings"
	"testing"

	android "github.com/malivvan/appkit/android"
)

func TestSafeBundleName(t *testing.T) {
	inputs := []string{"Pack Fixture", "../evil", `a\b`, "..", "", "a\x00b", "line\nbreak", "Café App"}
	for _, in := range inputs {
		got := safeBundleName(in)
		if got == "" || strings.ContainsAny(got, "/\\\x00\n\r") || strings.Contains(got, "..") || got == "." {
			t.Errorf("safeBundleName(%q) = %q is not a safe path component", in, got)
		}
	}
}

func TestDesktopEntryQuotesExec(t *testing.T) {
	d := desktopEntry("My App", "desc", `my "app"$x`, "icon")
	if !strings.Contains(d, `Exec="my \"app\"\$x"`) {
		t.Fatalf("Exec not quoted/escaped:\n%s", d)
	}
	if !strings.Contains(d, "Name=My App\n") {
		t.Fatalf("Name field wrong:\n%s", d)
	}
	// Newlines in display text must not break the single-line fields.
	d2 := desktopEntry("Line\nBreak", "", "app", "")
	if strings.Contains(d2, "Name=Line\nBreak") || !strings.Contains(d2, "Name=Line Break\n") {
		t.Fatalf("display name newline not neutralized:\n%s", d2)
	}
}

func TestValidatePackName(t *testing.T) {
	for _, ok := range []string{"my-app", "My App", "app.v2"} {
		if err := android.ValidatePackName("package.name", ok); err != nil {
			t.Errorf("ValidatePackName(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", "..", "../evil", "a/b", `a\b`, "a..b", "a\nb", " lead", "trail "} {
		if err := android.ValidatePackName("package.name", bad); err == nil {
			t.Errorf("ValidatePackName(%q) = nil, want error", bad)
		}
	}
}
