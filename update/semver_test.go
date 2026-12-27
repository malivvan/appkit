package update

import "testing"

func TestParseSemVer(t *testing.T) {
	cases := []struct {
		in   string
		want SemVer
	}{
		{"1.2.3", SemVer{1, 2, 3, ""}},
		{"v1.2.3", SemVer{1, 2, 3, ""}},
		{"V2.0.1", SemVer{2, 0, 1, ""}},
		{"1.2", SemVer{1, 2, 0, ""}},
		{"1", SemVer{1, 0, 0, ""}},
		{"1.2.3-beta.1", SemVer{1, 2, 3, "beta.1"}},
		{"1.2.3+build.7", SemVer{1, 2, 3, ""}},
	}
	for _, tc := range cases {
		got, err := ParseSemVer(tc.in)
		if err != nil {
			t.Errorf("ParseSemVer(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseSemVer(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "x.y.z", "1.2.3.4", "1..2", "-1.0.0"} {
		if _, err := ParseSemVer(bad); err == nil {
			t.Errorf("ParseSemVer(%q) expected error", bad)
		}
	}
}

func TestCompareSemVer(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2.3", "1.2.4", -1},
		{"1.2.10", "1.2.9", 1},
		{"v2.0.0", "1.9.9", 1},
		{"1.2.3-beta", "1.2.3", -1},
		{"1.2.3", "1.2.3-beta", 1},
		{"1.2.3-alpha", "1.2.3-beta", -1},
		{"1.2.3-beta.2", "1.2.3-beta.10", -1},
		{"1.2.3-alpha.1", "1.2.3-alpha.beta", -1},
		{"1.2.3-alpha", "1.2.3-alpha.1", -1},
		{"1.0", "1.0.0", 0},
	}
	for _, tc := range cases {
		a, err := ParseSemVer(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := ParseSemVer(tc.b)
		if err != nil {
			t.Fatal(err)
		}
		if got := Compare(a, b); got != tc.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestIsNewer(t *testing.T) {
	newer, err := IsNewer("v1.3.0", "1.2.9")
	if err != nil || !newer {
		t.Fatalf("IsNewer(1.3.0, 1.2.9) = %v, %v; want true, nil", newer, err)
	}
	newer, err = IsNewer("1.0.0", "1.0.0")
	if err != nil || newer {
		t.Fatalf("IsNewer(1.0.0, 1.0.0) = %v, %v; want false, nil", newer, err)
	}
}
