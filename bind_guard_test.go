package appkit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func resetScopeRegistryForTest() {
	scopeMu.Lock()
	scopeRegistry = map[string]scopeSpec{}
	scopeMu.Unlock()
}

func TestMatchPathGlob(t *testing.T) {
	cases := []struct {
		pattern, target string
		want            bool
	}{
		{"/a/b/c", "/a/b/c", true},
		{"/a/*/c", "/a/b/c", true},
		{"/a/*/c", "/a/b/d/c", false},
		{"/a/**", "/a/b", true},
		{"/a/**", "/a/b/c/d", true},
		{"/a/**/z", "/a/b/c/z", true},
		{"/a/**/z", "/a/z", true},
		{"/a/**/z", "/a/b/x", false},
		{"/a/*.txt", "/a/note.txt", true},
		{"/a/*.txt", "/a/nested/note.txt", false},
		{"/home/user/*", "/home/other/x", false},
	}
	for _, tc := range cases {
		if got := matchPathGlob(tc.pattern, tc.target); got != tc.want {
			t.Errorf("matchPathGlob(%q,%q) = %v, want %v", tc.pattern, tc.target, got, tc.want)
		}
	}
}

func TestGrantAllowsPath(t *testing.T) {
	base := filepath.Join(os.TempDir(), "appkit-scope-test")
	inside := filepath.Join(base, "sub", "file.txt")
	outside := filepath.Join(os.TempDir(), "other", "file.txt")

	allowTmp := PermissionGrant{Identifier: "fs.read", Allow: []ScopeGlob{"$TMP/**"}}
	if !grantAllowsPath(allowTmp, inside, "") {
		t.Fatal("$TMP/** should allow a path under TMP")
	}
	allowApp := PermissionGrant{Identifier: "fs.read", Allow: []ScopeGlob{"$APPCONFIG/**"}}
	if grantAllowsPath(allowApp, inside, "demo") {
		t.Fatal("$APPCONFIG/** must not allow a path under TMP")
	}
	// Deny wins over Allow.
	deny := PermissionGrant{
		Identifier: "fs.read",
		Allow:      []ScopeGlob{"$TMP/**"},
		Deny:       []ScopeGlob{"$TMP/appkit-scope-test/sub/**"},
	}
	if grantAllowsPath(deny, inside, "") {
		t.Fatal("Deny pattern should override Allow")
	}
	if !grantAllowsPath(deny, outside, "") {
		t.Fatal("non-denied path under Allow should pass")
	}
	// Empty Allow with non-empty Deny means everything except Deny.
	denyOnly := PermissionGrant{Identifier: "fs.read", Deny: []ScopeGlob{"$TMP/other/**"}}
	if !grantAllowsPath(denyOnly, inside, "") {
		t.Fatal("non-denied path should pass under deny-only grant")
	}
	if grantAllowsPath(denyOnly, outside, "") {
		t.Fatal("denied path should fail under deny-only grant")
	}
	// Unknown variable never matches.
	if grantAllowsPath(PermissionGrant{Identifier: "x", Allow: []ScopeGlob{"$UNKNOWN/**"}}, inside, "") {
		t.Fatal("unknown $VAR must not match")
	}
}

func TestGrantAllowsURL(t *testing.T) {
	g := PermissionGrant{Identifier: "http.get", Allow: []ScopeGlob{"https://*.example.com/v1/**"}}
	ok := []string{"https://api.example.com/v1/users", "https://docs.example.com/v1"}
	bad := []string{"http://api.example.com/v1/users", "https://evil.com/v1/users", "https://api.example.com/v2/users"}
	for _, u := range ok {
		if !grantAllowsURL(g, u) {
			t.Errorf("URL %q should be allowed", u)
		}
	}
	for _, u := range bad {
		if grantAllowsURL(g, u) {
			t.Errorf("URL %q should be denied", u)
		}
	}
	// Deny wins.
	deny := PermissionGrant{
		Identifier: "http.get",
		Allow:      []ScopeGlob{"https://api.example.com/**"},
		Deny:       []ScopeGlob{"https://api.example.com/admin/**"},
	}
	if grantAllowsURL(deny, "https://api.example.com/admin/keys") {
		t.Fatal("Deny URL pattern should win")
	}
	if !grantAllowsURL(deny, "https://api.example.com/public") {
		t.Fatal("allowed URL rejected")
	}
	// Non-http schemes never match URL scopes.
	if grantAllowsURL(PermissionGrant{Identifier: "x", Allow: []ScopeGlob{"https://example.com/**"}}, "ftp://example.com/") {
		t.Fatal("ftp URL should not match")
	}
}

func TestCheckScope(t *testing.T) {
	resetScopeRegistryForTest()
	defer resetScopeRegistryForTest()

	tmp := filepath.Join(os.TempDir(), "appkit-check-scope")
	RegisterScope("secured.read", []int{0}, []int{1})
	vs := &viewSecurity{
		strict: true,
		grants: map[string][]PermissionGrant{
			"secured.read": {{
				Identifier: "secured.read",
				Allow:      []ScopeGlob{"$TMP/**", "https://api.example.com/**"},
			}},
		},
	}
	w := &webview{security: vs}

	good, _ := json.Marshal([]string{filepath.Join(tmp, "a.txt"), "https://api.example.com/v1"})
	if err := w.checkScope("secured.read", good); err != nil {
		t.Fatalf("checkScope(good) = %v", err)
	}
	badPath, _ := json.Marshal([]string{filepath.Join(filepath.Dir(os.TempDir()), "outside.txt"), "https://api.example.com/v1"})
	if err := w.checkScope("secured.read", badPath); err == nil {
		t.Fatal("outside path accepted")
	}
	badURL, _ := json.Marshal([]string{filepath.Join(tmp, "a.txt"), "https://evil.example/v1"})
	if err := w.checkScope("secured.read", badURL); err == nil {
		t.Fatal("outside URL accepted")
	}
	badType, _ := json.Marshal([]any{123, "https://api.example.com/v1"})
	if err := w.checkScope("secured.read", badType); err == nil {
		t.Fatal("non-string path arg accepted")
	}
	// Unregistered bindings are name-gated only.
	if err := w.checkScope("unregistered", badPath); err != nil {
		t.Fatalf("unregistered binding scope check = %v", err)
	}
	// Non-strict views skip scope checks.
	legacy := &webview{security: &viewSecurity{}}
	if err := legacy.checkScope("secured.read", badPath); err != nil {
		t.Fatalf("non-strict scope check = %v", err)
	}
}

func TestCheckScopeAccessorSlot(t *testing.T) {
	resetScopeRegistryForTest()
	defer resetScopeRegistryForTest()

	RegisterScope("demo.write", []int{0}, nil)
	vs := &viewSecurity{
		strict: true,
		grants: map[string][]PermissionGrant{
			"demo.write": {{
				Identifier: "demo.write",
				Allow:      []ScopeGlob{"$TMP/**"},
			}},
		},
	}
	w := &webview{security: vs}
	outside, _ := json.Marshal([]string{filepath.Join(filepath.Dir(os.TempDir()), "outside.txt")})
	if err := w.checkScope("demo.write\x00set", outside); err == nil {
		t.Fatal("accessor setter slot bypassed scope validation")
	}
	inside, _ := json.Marshal([]string{filepath.Join(os.TempDir(), "ok.txt")})
	if err := w.checkScope("demo.write\x00set", inside); err != nil {
		t.Fatalf("accessor setter slot rejected allowed path: %v", err)
	}
	if got := bindingBaseName("demo.write\x00set"); got != "demo.write" {
		t.Fatalf("bindingBaseName = %q", got)
	}
}

func TestValidateScopeGlob(t *testing.T) {
	valid := []ScopeGlob{"$APPCONFIG/**", "/tmp/*/x", "https://*.example.com/v1/**", "https://example.com"}
	for _, g := range valid {
		if err := validateScopeGlob(g); err != nil {
			t.Errorf("validateScopeGlob(%q) = %v", g, err)
		}
	}
	bad := []ScopeGlob{"", "a\x00b", "https://", "ftp://example.com/*", "https://example.com/?q=1", "/tmp/[bad"}
	for _, g := range bad {
		if err := validateScopeGlob(g); err == nil {
			t.Errorf("validateScopeGlob(%q) should fail", g)
		}
	}
}

func TestScopeEventsIdentifierValidation(t *testing.T) {
	sec := Security{
		Strict: true,
		Capabilities: []Capability{{
			Windows:     []string{"main"},
			Permissions: []PermissionGrant{{Identifier: "events"}},
		}},
	}
	if err := validateSecurity(sec); err != nil {
		t.Fatalf("events permission rejected: %v", err)
	}
	if !strings.Contains("events", "event") {
		t.Fatal("unreachable")
	}
}
