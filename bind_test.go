package appkit

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBindEntryFuncBindsDirectly(t *testing.T) {
	w := &bindMethodsWebViewStub{bound: map[string]any{}}
	sum := func(a, b int) int { return a + b }
	names, err := bindSingle(w, "sum", sum)
	if err != nil {
		t.Fatalf("bindEntry: %v", err)
	}
	if len(names) != 1 || names[0] != "sum" {
		t.Fatalf("bindEntry names = %v, want [sum]", names)
	}
	if _, ok := w.bound["sum"]; !ok {
		t.Fatal("bindEntry did not bind the function under its name")
	}
	if len(w.bound) != 1 {
		t.Fatalf("bindEntry bound %d names, want exactly 1 (no method expansion)", len(w.bound))
	}
}

func TestMakeBindingFuncAndConstant(t *testing.T) {
	sum := func(a, b int) int { return a + b }
	b, err := newBinding(sum)
	if err != nil {
		t.Fatalf("newBinding(func): %v", err)
	}
	if b.kind != bindingFunc || b.fn == nil {
		t.Fatalf("func value: kind = %v, wrapper present = %v; want bindingFunc with a wrapper", b.kind, b.fn != nil)
	}

	cases := []struct {
		name string
		v    any
		want string
	}{
		{"int", 42, "42"},
		{"string", "hi", `"hi"`},
		{"bool", true, "true"},
		{"slice", []int{1, 2}, "[1,2]"},
		{"map", map[string]int{"a": 1}, `{"a":1}`},
		{"struct", struct{ X int }{X: 3}, `{"X":3}`},
	}
	for _, c := range cases {
		b, err := newBinding(c.v)
		if err != nil {
			t.Fatalf("newBinding(%s): %v", c.name, err)
		}
		if b.kind != bindingConst || b.fn != nil {
			t.Fatalf("newBinding(%s): kind = %v, want bindingConst", c.name, b.kind)
		}
		if b.value != c.want {
			t.Fatalf("newBinding(%s): value = %s, want %s", c.name, b.value, c.want)
		}
	}
}

func TestMakeBindingCallableArity(t *testing.T) {
	cases := []struct {
		name     string
		fn       any
		settable bool
	}{
		{"getter", func() (string, error) { return "", nil }, false},
		{"setter", func(s string) error { return nil }, true},
		{"plain2", func(a, b int) int { return a + b }, false},
		{"variadic", func(xs ...int) int { return 0 }, false},
	}
	for _, c := range cases {
		b, err := newBinding(c.fn)
		if err != nil {
			t.Fatalf("newBinding(%s): %v", c.name, err)
		}
		if b.kind != bindingFunc {
			t.Fatalf("newBinding(%s): kind = %v, want bindingFunc", c.name, b.kind)
		}
		if b.settable != c.settable {
			t.Fatalf("newBinding(%s): settable = %v, want %v", c.name, b.settable, c.settable)
		}
	}
	getter := func() (string, error) { return "now", nil }
	b, err := newBinding(getter)
	if err != nil || b.settable {
		t.Fatalf("getter classification: %+v, %v", b, err)
	}
}

func TestMakeBindingRejectsNilAndUnmarshalable(t *testing.T) {
	if _, err := newBinding(nil); err == nil {
		t.Fatal("newBinding(nil) should fail")
	}
	if _, err := newBinding((func())(nil)); err == nil {
		t.Fatal("newBinding(nil func) should fail")
	}
	if _, err := newBinding(make(chan int)); err == nil {
		t.Fatal("newBinding(chan) should fail: not JSON-encodable")
	}
	if _, err := newBinding(func() {}); err != nil {
		t.Fatalf("newBinding(func) should succeed: %v", err)
	}
}

func TestMakeBindingAccessorPair(t *testing.T) {
	getSize := func() string { return "7px" }
	setSize := func(v string) {}
	for _, pair := range []any{
		[2]any{getSize, setSize},
		[]any{getSize, setSize},
		[]any{func() string { return "x" }, func(string) {}},
	} {
		b, err := newBinding(pair)
		if err != nil {
			t.Fatalf("newBinding(pair %T): %v", pair, err)
		}
		if b.kind != bindingAccessor || b.fn == nil || b.set == nil {
			t.Fatalf("pair %T: kind = %v, want bindingAccessor with get+set wrappers", pair, b.kind)
		}
	}
	if _, err := newBinding([]any{getSize}); err == nil {
		t.Fatal("one-element func slice should fail (not JSON-encodable)")
	}
	if _, err := newBinding([]any{getSize, "not a func"}); err == nil {
		t.Fatal("pair with a non-func element should fail")
	}
	if _, err := newAccessorBinding(func(v string) {}, func(string) {}); err == nil {
		t.Fatal("getter with arguments must be rejected")
	}
	if _, err := newAccessorBinding(func() string { return "" }, func(a, b string) {}); err == nil {
		t.Fatal("setter with two arguments must be rejected")
	}
	if _, err := newAccessorBinding(func() string { return "x" }, nil); err != nil {
		t.Fatalf("getter-only accessor: %v", err)
	}
	if _, err := newAccessorBinding(nil, func(v string) {}); err != nil {
		t.Fatalf("setter-only accessor: %v", err)
	}
	if _, err := newAccessorBinding(nil, nil); err == nil {
		t.Fatal("accessor with neither side must be rejected")
	}
}

func TestBindEntriesExpansion(t *testing.T) {
	entries, err := newBindings("sum", func(a, b int) int { return a + b })
	if err != nil || len(entries) != 1 || entries[0].name != "sum" || entries[0].kind != bindingFunc {
		t.Fatalf("newBindings(func) = %+v, %v; want one func entry", entries, err)
	}
	entries, err = newBindings("app.size", func() string { return "x" }, func(v string) {})
	if err != nil {
		t.Fatalf("newBindings(pair): %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("newBindings(pair) len = %d, want 3 entries", len(entries))
	}
	if entries[0].name != "app.size" || entries[0].kind != bindingAccessor {
		t.Fatalf("marker entry = %+v, want accessor at app.size", entries[0])
	}
	want := []string{accessorGetterKey("app.size"), accessorSetterKey("app.size")}
	for i, n := range []string{entries[1].name, entries[2].name} {
		if n != want[i] || entries[i+1].kind != bindingFunc {
			t.Fatalf("dispatch entry %d = %+v, want func at %s", i, entries[i+1], want[i])
		}
	}
	asValue, err := newBindings("app.size", []any{
		func() string { return "x" },
		func(v string) {},
	})
	if err != nil || len(asValue) != 3 || asValue[0].name != "app.size" {
		t.Fatalf("newBindings(pair as value) = %+v, %v", asValue, err)
	}
	if _, err := newBindings("", func() {}); err == nil {
		t.Fatal("empty binding name must be rejected")
	}
	if _, err := newBindings("x", func() {}, func() {}, func() {}); err == nil {
		t.Fatal("three values must be rejected")
	}
}

func TestValidateBindNameSegmentRules(t *testing.T) {
	bad := []string{"", ".x", "x.", "a..b", "a b", "a.b c", "a\tb"}
	for _, name := range bad {
		if err := validateBindingName(name); err == nil {
			t.Errorf("validateBindingName(%q) = nil, want error", name)
		}
	}
	good := []string{"a", "a.b.c", "demo.theme", "appkit", "x1._y"}
	for _, name := range good {
		if err := validateBindingName(name); err != nil {
			t.Errorf("validateBindingName(%q) = %v, want nil", name, err)
		}
	}
	if err := validateBindingName("a\x00b"); err == nil {
		t.Error("validateBindingName with NUL must be rejected")
	}
}

func TestBindingsReplaceRemovesOldSyntheticKeys(t *testing.T) {
	m := map[string]binding{}
	replace := func(entries []binding) { replaceBindings(m, entries) }

	fn := binding{name: "demo.x", kind: bindingFunc, settable: true}
	replace([]binding{fn})
	if len(m) != 1 {
		t.Fatalf("after function bind: %d entries, want 1: %v", len(m), m)
	}
	acc, err := newBindings("demo.x", func() string { return "v" }, func(string) error { return nil })
	if err != nil {
		t.Fatalf("newBindings: %v", err)
	}
	replace(acc)
	if len(m) != 3 {
		t.Fatalf("after accessor bind: %d entries, want 3: %v", len(m), sortedKeys(m))
	}
	replace([]binding{binding{name: "demo.x", kind: bindingFunc, gettable: true}})
	if len(m) != 1 {
		t.Fatalf("after replace accessor with function: %d entries, want 1 (no stale synthetic keys): %v", len(m), sortedKeys(m))
	}
	if _, ok := m["demo.x\x00get"]; ok {
		t.Fatal("stale accessor get key survived a replace")
	}
}

func installCallFor(t *testing.T, val any) string {
	t.Helper()
	entries, err := newBindings("demo.fn", val)
	if err != nil {
		t.Fatalf("newBindings(%T): %v", val, err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	return bindInstallExpr(entries[0])
}

func TestInstallCallAritySelection(t *testing.T) {
	if got := installCallFor(t, func() string { return "x" }); got != `onBind("demo.fn")` {
		t.Errorf("zero-arg -> %s", got)
	}
	if got := installCallFor(t, func(s string) string { return s }); got != `onBindSetter("demo.fn")` {
		t.Errorf("one-arg -> %s", got)
	}
	if got := installCallFor(t, func(a, b int) int { return a + b }); got != `onBindFn("demo.fn")` {
		t.Errorf("two-arg -> %s", got)
	}
	if got := installCallFor(t, func(args ...string) {}); got != `onBind("demo.fn")` {
		t.Errorf("empty variadic -> %s", got)
	}
	if got := installCallFor(t, func(prefix string, args ...string) {}); got != `onBindFn("demo.fn")` {
		t.Errorf("variadic with required arg -> %s", got)
	}
}

func TestCreateBindScriptSortedDeterministic(t *testing.T) {
	entries := []binding{
		{name: "zeta", kind: bindingFunc, settable: true},
		{name: "demo.a", kind: bindingConst, value: `{"k":1}`},
		{name: "alpha", kind: bindingFunc, gettable: true},
		{name: "demo.b", kind: bindingFunc},
	}
	script := buildBindScript(entries)
	zPos := strings.Index(script, `w.onBindSetter("zeta")`)
	aPos := strings.Index(script, `w.onBindValue("demo.a",`)
	alphaPos := strings.Index(script, `w.onBind("alpha")`)
	bPos := strings.Index(script, `w.onBindFn("demo.b")`)
	order := []int{alphaPos, aPos, bPos, zPos}
	for i, p := range order {
		if p < 0 {
			t.Fatalf("installer call %d missing from script:\n%s", i, script)
		}
	}
	for i := 1; i < len(order); i++ {
		if order[i-1] > order[i] {
			t.Fatalf("script not sorted by name:\n%s", script)
		}
	}
	if !strings.HasSuffix(script, "w.freezeBinds();\n})();") {
		t.Fatalf("script must end with freezeBinds:\n%s", script)
	}
	if again := buildBindScript(entries); again != script {
		t.Fatal("buildBindScript is not deterministic for the same entries")
	}
}

func TestLiveBindScriptGuardsAndReports(t *testing.T) {
	script := buildLiveBindScript([]binding{{name: "demo.x", kind: bindingFunc, gettable: true}})
	if !strings.Contains(script, "var w=window.__webview__;if(!w){return;}") {
		t.Fatalf("live bind script lost its bridge guard: %s", script)
	}
	if !strings.Contains(script, `method:"`+methodBindError+`"`) {
		t.Fatalf("live bind script does not report install failures: %s", script)
	}
	if !strings.Contains(script, "w.freezeBinds()") {
		t.Fatalf("live bind script must freeze after installs: %s", script)
	}
	unbind := buildLiveUnbindScript("demo.x")
	if !strings.Contains(unbind, `w.onUnbind("demo.x")`) {
		t.Fatalf("live unbind script: %s", unbind)
	}
	if !strings.Contains(unbind, `method:"`+methodBindError+`"`) {
		t.Fatalf("live unbind script does not report failures: %s", unbind)
	}
	if empty := buildLiveBindScript(nil); empty != "" {
		t.Fatalf("buildLiveBindScript(nil) = %q, want empty", empty)
	}
}

func FuzzValidateBindName(f *testing.F) {
	for _, seed := range []string{"demo.theme", "a..b", ".x", "x.", "a b", "", "\x00"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		err := validateBindingName(name)
		if err != nil {
			return
		}
		if name == "" {
			t.Fatal("accepted an empty name")
		}
		for _, seg := range strings.Split(name, ".") {
			if seg == "" {
				t.Fatalf("accepted name with an empty segment: %q", name)
			}
			if strings.ContainsAny(seg, " \t\r\n") {
				t.Fatalf("accepted name with whitespace: %q", name)
			}
		}
	})
}

func FuzzMakeFuncWrapperArgDecode(f *testing.F) {
	fn := func(prefix string, n int, rest ...float64) string { return prefix }
	wrapper, err := wrapBinding(fn)
	if err != nil {
		f.Fatal(err)
	}
	for _, seed := range []string{`["p"]`, `["p",1]`, `["p",1,2.5]`, `["p","x"]`, `[]`, `{"a":1}`, `"p"`, `[1,2]`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		_, _ = wrapper("", json.RawMessage(raw))
	})
}

func TestGeneratedScriptsParse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	scripts := map[string]string{
		"appRegions": buildRegionScript(true, true, "unix"),
		"bridge":     buildInitScript("function(m){}"),
		"events":     buildEventsScript("events"),
		"bind": buildBindScript([]binding{
			{name: "demo.a", kind: bindingConst, value: `{"k":1}`},
			{name: "demo.b", kind: bindingAccessor},
			{name: "demo.c", kind: bindingFunc, settable: true},
			{name: "demo.d", kind: bindingFunc, gettable: true},
			{name: "demo.e", kind: bindingFunc},
		}),
		"liveBind":   buildLiveBindScript([]binding{{name: "demo.x", kind: bindingFunc, gettable: true}}),
		"liveUnbind": buildLiveUnbindScript("demo.x"),
	}
	for name, src := range scripts {
		file := filepath.Join(t.TempDir(), name+".js")
		if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		out, err := exec.Command(node, "--check", file).CombinedOutput()
		if err != nil {
			t.Fatalf("node --check failed for the %s script: %v\n%s", name, err, out)
		}
	}
}

func TestSerialQueueRunsInOrder(t *testing.T) {
	var q workQueue
	const n = 200
	got := make([]int, 0, n)
	done := make(chan struct{})
	for i := 0; i < n; i++ {
		i, last := i, i == n-1
		q.do(func() {
			got = append(got, i)
			if last {
				close(done)
			}
		})
	}
	<-done
	if len(got) != n {
		t.Fatalf("ran %d tasks, want %d", len(got), n)
	}
	for pos, task := range got {
		if task != pos {
			t.Fatalf("task %d ran at position %d - workQueue is out of order", task, pos)
		}
	}
}

func TestJoinedScriptsAreStatementSafe(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	post := `function(message) {
  return window.__appkitbridge__.postMessage(message);
}`
	scripts := []string{
		buildInitScript(post),
		buildEventsScript("events"),
		buildBindScript([]binding{{
			name: "api.ping", kind: bindingFunc, gettable: true,
			fn: func(id string, params json.RawMessage) (any, error) { return "pong", nil },
		}}),
	}
	cases := map[string]string{
		"joined": joinScripts(scripts...),
		// Every generated script is also semicolon-terminated on its own, so
		// naive newline concatenation cannot recreate the Android ASI bug.
		"naive": strings.Join(scripts, "\n"),
	}
	for name, src := range cases {
		harness := `
const posts = [];
global.window = global;
window.crypto = { getRandomValues: function(a) { for (let i = 0; i < a.length; i++) { a[i] = i + 1; } return a; } };
window.__appkitbridge__ = { postMessage: function(m) { posts.push(JSON.parse(m)); } };
` + src + `
if (typeof window.api !== 'object' || typeof window.api.ping !== 'function') {
  console.error('window.api.ping missing');
  process.exit(1);
}
const pending = window.api.ping();
if (posts.length !== 1 || posts[0].method !== 'api.ping') {
  console.error('unexpected posts: ' + JSON.stringify(posts));
  process.exit(1);
}
window.__webview__.onReply(posts[0].id, 0, 'pong');
pending.then(function(v) {
  if (v !== 'pong') { process.exit(1); }
  console.log('PASS');
}, function(e) { console.error(e); process.exit(1); });
`
		cmd := exec.Command(node, "-")
		cmd.Stdin = strings.NewReader(harness)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s runtime script failed: %v\n%s", name, err, out)
		}
		if !strings.Contains(string(out), "PASS") {
			t.Fatalf("%s runtime script did not pass: %s", name, out)
		}
	}
}

// --- argument scope validation tests ---

// tempOutsidePath returns a path outside os.TempDir(). On macOS os.TempDir()
// can end with a path separator, so clean it before taking the parent.
func tempOutsidePath(name string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(os.TempDir())), name)
}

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
	badPath, _ := json.Marshal([]string{tempOutsidePath("outside.txt"), "https://api.example.com/v1"})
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
	outside, _ := json.Marshal([]string{tempOutsidePath("outside.txt")})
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

func TestGrantAllowsURLDefaultPort(t *testing.T) {
	g := PermissionGrant{
		Identifier: "http.get",
		Allow:      []ScopeGlob{"https://api.example.com/**"},
		Deny:       []ScopeGlob{"https://api.example.com:443/admin/**"},
	}
	if grantAllowsURL(g, "https://api.example.com/admin/keys") {
		t.Fatal("explicit :443 deny must match the port-less URL")
	}
	if !grantAllowsURL(g, "https://api.example.com:443/public") {
		t.Fatal("explicit :443 allow should match")
	}
	if grantAllowsURL(g, "https://api.example.com:8443/admin/keys") {
		t.Fatal("non-default port must not match a default-port pattern")
	}
}

func TestGrantAllowsPathSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	allowed := filepath.Join(base, "docs")
	outside := filepath.Join(base, "secret")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "passwd"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(allowed, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	g := PermissionGrant{Identifier: "fs.read", Allow: []ScopeGlob{ScopeGlob(filepath.ToSlash(allowed) + "/**")}}
	if grantAllowsPath(g, filepath.Join(link, "passwd"), "") {
		t.Fatal("symlink escape from an allowed directory must be denied")
	}
	if !grantAllowsPath(g, filepath.Join(allowed, "file.txt"), "") {
		t.Fatal("normal path under the allowed directory must pass")
	}
}

type zzTypedNilError struct{}

func (*zzTypedNilError) Error() string { return "boom" }

func TestWrapBindingTypedNilError(t *testing.T) {
	b, err := newBinding(func() *zzTypedNilError { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, rerr := b.fn("id", json.RawMessage(`[]`)); rerr != nil {
		t.Fatalf("typed-nil single error return became %v", rerr)
	}
	b2, err := newBinding(func() (int, *zzTypedNilError) { return 7, nil })
	if err != nil {
		t.Fatal(err)
	}
	res, rerr := b2.fn("id", json.RawMessage(`[]`))
	if rerr != nil {
		t.Fatalf("typed-nil value+error return became %v", rerr)
	}
	if res != 7 {
		t.Fatalf("value = %v, want 7", res)
	}
}

func TestIsAccessorSlot(t *testing.T) {
	for _, n := range []string{"x\x00get", "x\x00set"} {
		if !isAccessorSlot(n) {
			t.Errorf("isAccessorSlot(%q) = false, want true", n)
		}
	}
	for _, n := range []string{"x", "xget", "x\x00other", ""} {
		if isAccessorSlot(n) {
			t.Errorf("isAccessorSlot(%q) = true, want false", n)
		}
	}
}

func TestStageBindings(t *testing.T) {
	get := func() string { return "v" }
	set := func(string) {}
	prepared, live, err := stageBindings([]bindItem{
		{name: "acc", vals: []any{get, set}},
		{name: "fn", vals: []any{func(a int) int { return a }}},
	})
	if err != nil {
		t.Fatalf("stageBindings: %v", err)
	}
	if len(prepared) != 2 {
		t.Fatalf("prepared = %d, want 2", len(prepared))
	}
	if len(prepared[0].entries) != 3 {
		t.Fatalf("accessor entries = %d, want 3 (pair + get + set slots)", len(prepared[0].entries))
	}
	if len(live) != 2 {
		t.Fatalf("live = %d, want 2 (accessor + fn)", len(live))
	}
	if _, _, err := stageBindings([]bindItem{{name: "", vals: []any{get}}}); err == nil {
		t.Fatal("invalid binding name must error")
	}
}

func TestCloneBinds(t *testing.T) {
	if cloneBinds(nil) != nil {
		t.Fatal("cloneBinds(nil) must be nil")
	}
	orig := map[string]any{"a": 1}
	dup := cloneBinds(orig)
	dup["b"] = 2
	if _, ok := orig["b"]; ok {
		t.Fatal("cloneBinds shared the map with the original")
	}
	if dup["a"] != 1 {
		t.Fatalf("clone missing entry: %v", dup)
	}
}

func TestIsNilErrorValue(t *testing.T) {
	var nilPtr *zzTypedNilError
	if !isNilErrorValue(reflect.Value{}) {
		t.Fatal("invalid reflect.Value must be nil")
	}
	if !isNilErrorValue(reflect.ValueOf(nilPtr)) {
		t.Fatal("typed nil pointer must be nil")
	}
	if isNilErrorValue(reflect.ValueOf(&zzTypedNilError{})) {
		t.Fatal("non-nil pointer must not be nil")
	}
	var zero int
	if !isNilErrorValue(reflect.ValueOf(zero)) {
		t.Fatal("zero int must be nil")
	}
	if isNilErrorValue(reflect.ValueOf(1)) {
		t.Fatal("non-zero int must not be nil")
	}
	var nilSlice []int
	if !isNilErrorValue(reflect.ValueOf(nilSlice)) {
		t.Fatal("nil slice must be nil")
	}
}

func TestWorkQueueDoRejectsWhenFull(t *testing.T) {
	var q workQueue
	done := make(chan struct{})
	if !q.do(func() { close(done) }) {
		t.Fatal("do rejected the first task")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not run the queued task")
	}

	full := &workQueue{tasks: make([]func(), maxQueuedCalls)}
	if full.do(func() {}) {
		t.Fatal("do accepted a task when the queue is at capacity")
	}
}

func TestReportBindFailureNoPanic(t *testing.T) {
	reportBindFailure(json.RawMessage(`[{"name":"x","error":"boom"}]`))
	reportBindFailure(json.RawMessage(`not json`))
	reportBindFailure(nil)
}

func TestAccessorKey(t *testing.T) {
	fn := func(id string, params json.RawMessage) (any, error) { return nil, nil }
	if got := accessorKey(nil, "x", true); got != "" {
		t.Fatalf("nil getter key = %q, want empty", got)
	}
	if got := accessorKey(nil, "x", false); got != "" {
		t.Fatalf("nil setter key = %q, want empty", got)
	}
	if got := accessorKey(fn, "x", true); got != accessorGetterKey("x") {
		t.Fatalf("getter key = %q, want %q", got, accessorGetterKey("x"))
	}
	if got := accessorKey(fn, "x", false); got != accessorSetterKey("x") {
		t.Fatalf("setter key = %q, want %q", got, accessorSetterKey("x"))
	}
}

func TestNewAccessorBindingValidation(t *testing.T) {
	// Getter must take no arguments.
	if _, err := newAccessorBinding(func(int) {}, func(string) {}); err == nil {
		t.Fatal("accessor getter with an argument must be rejected")
	}
	// Setter must take exactly one non-variadic argument.
	if _, err := newAccessorBinding(nil, func() {}); err == nil {
		t.Fatal("accessor setter with no argument must be rejected")
	}
	if _, err := newAccessorBinding(nil, func(...string) {}); err == nil {
		t.Fatal("variadic accessor setter must be rejected")
	}
	// Both sides missing is rejected.
	if _, err := newAccessorBinding(nil, nil); err == nil {
		t.Fatal("accessor with no getter or setter must be rejected")
	}
	// A valid getter-only accessor is accepted.
	b, err := newAccessorBinding(func() string { return "v" }, nil)
	if err != nil {
		t.Fatalf("valid getter-only accessor: %v", err)
	}
	if b.kind != bindingAccessor || b.fn == nil || b.set != nil {
		t.Fatalf("getter-only accessor = %+v", b)
	}
}
