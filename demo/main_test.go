//go:build !android

package main

import (
	"io/fs"
	"testing"
)

func TestDemoHelpers(t *testing.T) {
	root := assetsRoot()
	if _, err := fs.Stat(root, "index.html"); err != nil {
		t.Fatalf("assetsRoot missing index.html: %v", err)
	}
	if _, err := fs.Stat(root, "app.js"); err != nil {
		t.Fatalf("assetsRoot missing app.js: %v", err)
	}
	if code := summarize(nil); code != 1 {
		t.Fatalf("summarize(nil) = %d, want 1", code)
	}
	if code := summarize([]testReport{{Name: "a", Pass: true}, {Name: "b", Pass: true}}); code != 0 {
		t.Fatalf("summarize(all pass) = %d, want 0", code)
	}
	if code := summarize([]testReport{{Name: "a", Pass: true}, {Name: "b", Detail: "boom"}}); code != 1 {
		t.Fatalf("summarize(with fail) = %d, want 1", code)
	}
	grants := demoPermissions()
	if len(grants) == 0 {
		t.Fatal("demoPermissions returned none")
	}
	seen := map[string]bool{}
	for _, g := range grants {
		seen[g.Identifier] = true
	}
	for _, want := range []string{"demoEcho", "demoPlatform", "events"} {
		if !seen[want] {
			t.Errorf("demoPermissions missing %q", want)
		}
	}
	if platformBindings() != nil {
		t.Fatal("platformBindings on desktop should be nil")
	}
}
