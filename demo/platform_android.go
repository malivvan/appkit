//go:build android && cgo

package main

import (
	"encoding/json"

	"github.com/malivvan/appkit"
)

// platformBindings exposes Android-only native capabilities to the demo page.
// The page reveals its Mobile section only when these bindings are present.
func platformBindings() map[string]any {
	return map[string]any{
		"demoAndroidInfo": func() string {
			return appkit.Android.AppInfoJSON()
		},
		"demoAndroidSafeArea": func() string {
			return appkit.Android.SafeAreaJSON()
		},
		"demoAndroidShare": func(text string) string {
			payload, _ := json.Marshal(map[string]string{"text": text})
			appkit.Android.Share(string(payload))
			return ""
		},
		"demoAndroidHaptic": func() string {
			appkit.Android.Haptic("impact-medium")
			return ""
		},
		"demoAndroidKeepAwake": func(on bool) string {
			appkit.Android.SetKeepAwake(on)
			return ""
		},
		"demoAndroidStatusBar": func(style string) string {
			payload, _ := json.Marshal(map[string]any{"style": style})
			appkit.Android.SetStatusBar(string(payload))
			return ""
		},
		"demoAndroidOrientation": func(mode string) string {
			appkit.Android.SetOrientation(mode)
			return ""
		},
	}
}
