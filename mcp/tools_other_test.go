//go:build !android

package mcp

import "testing"

func TestAndroidToolsNilOnDesktop(t *testing.T) {
	if tools := AndroidTools(); len(tools) != 0 {
		t.Fatalf("AndroidTools on non-Android = %d tools, want 0", len(tools))
	}
}
