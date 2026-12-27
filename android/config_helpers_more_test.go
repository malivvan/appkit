package android

import "testing"

func TestConfigScalarHelpersExtra(t *testing.T) {
	if got := parseScalar(`"quoted"`); got != "quoted" {
		t.Fatalf("parseScalar quoted = %v", got)
	}
	if got := parseScalar(`'single'`); got != "single" {
		t.Fatalf("parseScalar single = %v", got)
	}
	if got := parseScalar("true"); got != true {
		t.Fatalf("parseScalar true = %v", got)
	}
	if got := parseScalar("false"); got != false {
		t.Fatalf("parseScalar false = %v", got)
	}
	if got := parseScalar("42"); got != 42 {
		t.Fatalf("parseScalar int = %v", got)
	}
	if got := parseScalar("plain"); got != "plain" {
		t.Fatalf("parseScalar plain = %v", got)
	}
	if got := unquote("plain"); got != "plain" {
		t.Fatalf("unquote plain = %v", got)
	}
	if got, err := parseScalarOrList("[a, b, c]"); err != nil {
		t.Fatalf("parseScalarOrList: %v", err)
	} else if list, ok := got.([]any); !ok || len(list) != 3 {
		t.Fatalf("parseScalarOrList list = %#v", got)
	}
	if got, err := parseScalarOrList("[]"); err != nil {
		t.Fatalf("parseScalarOrList empty: %v", err)
	} else if list, ok := got.([]any); !ok || len(list) != 0 {
		t.Fatalf("parseScalarOrList empty = %#v", got)
	}
	if _, err := parseScalarOrList("[unterminated"); err == nil {
		t.Fatal("parseScalarOrList unterminated should fail")
	}
	if _, ok := asInt("12"); !ok {
		t.Fatal("asInt string failed")
	}
	if _, ok := asInt(12); !ok {
		t.Fatal("asInt int failed")
	}
	if _, ok := asInt("x"); ok {
		t.Fatal("asInt invalid should fail")
	}
	if _, ok := asInt(nil); ok {
		t.Fatal("asInt nil should fail")
	}
	if m := asMap(map[string]any{"a": 1}); m == nil {
		t.Fatal("asMap valid returned nil")
	}
	if asMap("x") != nil {
		t.Fatal("asMap invalid should return nil")
	}
}
