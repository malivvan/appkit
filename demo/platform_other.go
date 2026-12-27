//go:build !android

package main

// platformBindings returns no extra bindings on desktop; the page keeps its
// desktop sections and hides the Mobile/Android section.
func platformBindings() map[string]any { return nil }
