package systray

import "testing"

func TestNormalizeKeyToken(t *testing.T) {
	cases := map[string]string{
		"a":         "A",
		"space":     "Space",
		"enter":     "Return",
		"return":    "Return",
		"escape":    "Escape",
		"esc":       "Escape",
		"tab":       "Tab",
		"backspace": "Backspace",
		"delete":    "Delete",
		"del":       "Delete",
		"up":        "Up",
		"down":      "Down",
		"left":      "Left",
		"right":     "Right",
		"home":      "Home",
		"end":       "End",
		"pageup":    "PageUp",
		"pgup":      "PageUp",
		"pagedown":  "PageDown",
		"pgdn":      "PageDown",
		"f1":        "F1",
		"f12":       "F12",
		"f0":        "f0",
		"f13":       "f13",
		"weird":     "weird",
	}
	for in, want := range cases {
		if got := normalizeKeyToken(in); got != want {
			t.Errorf("normalizeKeyToken(%q) = %q, want %q", in, got, want)
		}
	}
}
