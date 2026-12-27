//go:build android

package mcp

import (
	"encoding/json"

	"github.com/malivvan/appkit"
)

func decodeArgs(args json.RawMessage, dst any) error {
	if len(args) == 0 {
		return nil
	}
	return json.Unmarshal(args, dst)
}

// AndroidTools returns the Android native capability surface (accessibility,
// notifications, secure storage, ...) as MCP tools wired to appkit.Android.
func AndroidTools() []Tool {
	return []Tool{
		{
			Name:        "android.performGlobalAction",
			Description: "Perform an accessibility global action (back, home, recents, notifications, quicksettings, power, lock, screenshot).",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"action": map[string]any{"type": "string"}},
				"required":   []string{"action"},
			},
			Handler: func(args json.RawMessage) (any, error) {
				var a struct {
					Action string `json:"action"`
				}
				if err := decodeArgs(args, &a); err != nil {
					return nil, err
				}
				appkit.Android.PerformGlobalAction(a.Action)
				return `{"ok":true}`, nil
			},
		},
		{
			Name:        "android.dispatchGesture",
			Description: "Dispatch a gesture (tap/swipe/longpress) via the accessibility service.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"gestures": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
				},
				"required": []string{"gestures"},
			},
			Handler: func(args json.RawMessage) (any, error) {
				appkit.Android.DispatchGesture(string(args))
				return `{"ok":true}`, nil
			},
		},
		{
			Name:        "android.accessibilitySnapshot",
			Description: "Return the active window's accessibility tree as JSON.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Handler: func(args json.RawMessage) (any, error) {
				return appkit.Android.AccessibilitySnapshot(), nil
			},
		},
		{
			Name:        "android.accessibilityFind",
			Description: "Find accessibility nodes matching a text/content-description/view-id query.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"query": map[string]any{"type": "string"}},
				"required":   []string{"query"},
			},
			Handler: func(args json.RawMessage) (any, error) {
				var a struct {
					Query string `json:"query"`
				}
				if err := decodeArgs(args, &a); err != nil {
					return nil, err
				}
				return appkit.Android.AccessibilityFind(a.Query), nil
			},
		},
		{
			Name:        "android.accessibilityNodeAction",
			Description: "Perform an action (click/longClick/scroll/focus/setText) on a node by snapshot key.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"key":    map[string]any{"type": "string"},
					"action": map[string]any{"type": "string"},
					"text":   map[string]any{"type": "string"},
				},
				"required": []string{"key", "action"},
			},
			Handler: func(args json.RawMessage) (any, error) {
				appkit.Android.AccessibilityNodeAction(string(args))
				return `{"ok":true}`, nil
			},
		},
		{
			Name:        "android.accessibilityScreenshot",
			Description: "Capture a screenshot (Android 11+); result delivered as the common:screenshot event.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Handler: func(args json.RawMessage) (any, error) {
				appkit.Android.AccessibilityScreenshot()
				return `{"ok":true}`, nil
			},
		},
		{
			Name:        "android.notify",
			Description: "Post a local notification (supports actions, inline reply, channels and groups).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title": map[string]any{"type": "string"},
					"body":  map[string]any{"type": "string"},
					"json":  map[string]any{"type": "string"},
				},
			},
			Handler: func(args json.RawMessage) (any, error) {
				var a struct {
					Title string `json:"title"`
					Body  string `json:"body"`
					JSON  string `json:"json"`
				}
				if err := decodeArgs(args, &a); err != nil {
					return nil, err
				}
				payload := a.JSON
				if payload == "" {
					b, _ := json.Marshal(map[string]string{"title": a.Title, "body": a.Body})
					payload = string(b)
				}
				appkit.Android.Notify(payload)
				return `{"ok":true}`, nil
			},
		},
		{
			Name:        "android.share",
			Description: "Present the system share chooser.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text": map[string]any{"type": "string"},
					"url":  map[string]any{"type": "string"},
				},
			},
			Handler: func(args json.RawMessage) (any, error) {
				var a struct {
					Text string `json:"text"`
					URL  string `json:"url"`
				}
				if err := decodeArgs(args, &a); err != nil {
					return nil, err
				}
				b, _ := json.Marshal(map[string]string{"text": a.Text, "url": a.URL})
				appkit.Android.Share(string(b))
				return `{"ok":true}`, nil
			},
		},
		{
			Name:        "android.openURL",
			Description: "Open a URL in the system browser.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"url": map[string]any{"type": "string"}},
				"required":   []string{"url"},
			},
			Handler: func(args json.RawMessage) (any, error) {
				var a struct {
					URL string `json:"url"`
				}
				if err := decodeArgs(args, &a); err != nil {
					return nil, err
				}
				appkit.Android.OpenURL(a.URL)
				return `{"ok":true}`, nil
			},
		},
		{
			Name:        "android.secureGet",
			Description: "Read a value from encrypted storage.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"key": map[string]any{"type": "string"}},
				"required":   []string{"key"},
			},
			Handler: func(args json.RawMessage) (any, error) {
				var a struct {
					Key string `json:"key"`
				}
				if err := decodeArgs(args, &a); err != nil {
					return nil, err
				}
				v, found, err := appkit.Android.SecureGet(a.Key)
				if err != nil {
					return nil, err
				}
				b, _ := json.Marshal(map[string]any{"found": found, "value": v})
				return string(b), nil
			},
		},
		{
			Name:        "android.secureSet",
			Description: "Store a value in encrypted storage.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"key":   map[string]any{"type": "string"},
					"value": map[string]any{"type": "string"},
				},
				"required": []string{"key", "value"},
			},
			Handler: func(args json.RawMessage) (any, error) {
				var a struct {
					Key   string `json:"key"`
					Value string `json:"value"`
				}
				if err := decodeArgs(args, &a); err != nil {
					return nil, err
				}
				if err := appkit.Android.SecureSet(a.Key, a.Value); err != nil {
					return nil, err
				}
				return `{"ok":true}`, nil
			},
		},
		{
			Name:        "android.getLocation",
			Description: "Request a one-shot location fix; result arrives as the common:location event.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Handler: func(args json.RawMessage) (any, error) {
				appkit.Android.GetLocation()
				return `{"ok":true}`, nil
			},
		},
		{
			Name:        "android.checkPermission",
			Description: "Report whether a runtime permission (by canonical key) is granted.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"key": map[string]any{"type": "string"}},
				"required":   []string{"key"},
			},
			Handler: func(args json.RawMessage) (any, error) {
				var a struct {
					Key string `json:"key"`
				}
				if err := decodeArgs(args, &a); err != nil {
					return nil, err
				}
				b, _ := json.Marshal(map[string]bool{"granted": appkit.Android.CheckPermission(a.Key)})
				return string(b), nil
			},
		},
		{
			Name:        "android.schedule",
			Description: "Arm a one-shot background alarm that delivers a payload as the common:schedule event.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":          map[string]any{"type": "integer"},
					"triggerAtMs": map[string]any{"type": "integer"},
					"payload":     map[string]any{"type": "string"},
				},
				"required": []string{"triggerAtMs"},
			},
			Handler: func(args json.RawMessage) (any, error) {
				appkit.Android.Schedule(string(args))
				return `{"ok":true}`, nil
			},
		},
	}
}
