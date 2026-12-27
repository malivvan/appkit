package menu

import "testing"

func TestParseAccelerator(t *testing.T) {
	cases := []struct {
		in   string
		want accelerator
		ok   bool
	}{
		{"Ctrl+N", accelerator{Ctrl: true, Key: "N"}, true},
		{"Cmd+Shift+S", accelerator{Super: true, Shift: true, Key: "S"}, true},
		{"Alt+F4", accelerator{Alt: true, Key: "F4"}, true},
		{"ctrl+alt+delete", accelerator{Ctrl: true, Alt: true, Key: "Delete"}, true},
		{"Cmd+Q", accelerator{Super: true, Key: "Q"}, true},
		{"F5", accelerator{Key: "F5"}, true},
		{"Win+Space", accelerator{Super: true, Key: "Space"}, true},
		{"", accelerator{}, false},
		{"Ctrl+", accelerator{}, false},
		{"Ctrl+Bogus+S", accelerator{}, false},
	}
	for _, tc := range cases {
		got, ok := parseAccelerator(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseAccelerator(%q) = %+v, %v; want %+v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
