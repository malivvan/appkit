package dialog

import (
	"slices"
	"testing"
)

func TestCleanExtensions(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"empty", nil, nil},
		{"plain", []string{"png", "jpg"}, []string{"png", "jpg"}},
		{"leading dots stripped", []string{".afoil", ".dat"}, []string{"afoil", "dat"}},
		{"wildcard star disables", []string{"png", "*"}, nil},
		{"wildcard empty disables", []string{"png", ""}, nil},
		{"lone dot disables", []string{"."}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := normalizeExtensions(c.in)
			if !slices.Equal(got, c.want) {
				t.Fatalf("cleanExtensions(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestFilterExtensions(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		want []string
	}{
		{"zero options", Options{}, nil},
		{"extensions only", Options{Extensions: []string{"png", "jpg"}}, []string{"png", "jpg"}},
		{"filters win over extensions", Options{
			Extensions: []string{"png"},
			Filters:    []FileFilter{{Name: "Docs", Extensions: []string{"md", ".txt"}}},
		}, []string{"md", "txt"}},
		{"filters merged across entries", Options{
			Filters: []FileFilter{{Extensions: []string{"a"}}, {Extensions: []string{"b"}}},
		}, []string{"a", "b"}},
		{"filter wildcard disables", Options{
			Filters: []FileFilter{{Extensions: []string{"a"}}, {Extensions: []string{"*"}}},
		}, nil},
		{"extensions wildcard disables with filters absent", Options{Extensions: []string{"a", ""}}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := extensionList(c.opts)
			if !slices.Equal(got, c.want) {
				t.Fatalf("filterExtensions(%+v) = %q, want %q", c.opts, got, c.want)
			}
		})
	}
}

func TestOnePathAndFirstOrEmpty(t *testing.T) {
	if got := onePath(""); got != nil {
		t.Fatalf("onePath(\"\") = %v, want nil", got)
	}
	if got := onePath("/tmp/x"); len(got) != 1 || got[0] != "/tmp/x" {
		t.Fatalf("onePath(\"/tmp/x\") = %v", got)
	}
	if got := firstOrEmpty(nil); got != "" {
		t.Fatalf("firstOrEmpty(nil) = %q, want empty", got)
	}
	if got := firstOrEmpty([]string{"a", "b"}); got != "a" {
		t.Fatalf("firstOrEmpty = %q, want a", got)
	}
}

func TestOpenRejectsUnknownType(t *testing.T) {
	paths, err := Open(Options{Type: Type("bogus")})
	if err == nil {
		t.Fatal("unknown dialog type must return an error")
	}
	if paths != nil {
		t.Fatalf("paths = %v, want nil", paths)
	}
}
