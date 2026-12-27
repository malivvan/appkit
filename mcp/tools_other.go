//go:build !android

package mcp

// AndroidTools returns nil on non-Android platforms (the Android native
// capability surface is only available on Android).
func AndroidTools() []Tool { return nil }
