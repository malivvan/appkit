package appkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"unicode"
)

var errInterface = reflect.TypeFor[error]()

type bindingKind uint8

const (
	bindingFunc bindingKind = iota
	bindingConst
	bindingAccessor
)

// binding is one installed name: a Go function (kind bindingFunc, possibly a
// getter/setter accessor), an immutable constant, or an accessor pair.
type binding struct {
	name     string
	kind     bindingKind
	fn       func(id string, params json.RawMessage) (any, error)
	set      func(id string, params json.RawMessage) (any, error)
	settable bool
	gettable bool
	value    string
}

// newBinding classifies v by kind alone: a func becomes callable, a two-element
// [getter, setter] pair becomes an accessor, and anything else is marshalled as
// a constant. No struct walking or tags.
func newBinding(v any) (binding, error) {
	if v == nil {
		return binding{}, errors.New("cannot bind a nil value")
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Func {
		if rv.IsNil() {
			return binding{}, errors.New("cannot bind a nil function")
		}
		wrapper, err := wrapBinding(v)
		if err != nil {
			return binding{}, err
		}
		ft := rv.Type()
		required := ft.NumIn()
		if ft.IsVariadic() {
			required--
		}
		return binding{
			kind:     bindingFunc,
			fn:       wrapper,
			settable: ft.NumIn() == 1 && !ft.IsVariadic(),
			gettable: required == 0,
		}, nil
	}
	if g, s, ok := asFuncPair(v); ok {
		return newAccessorBinding(g, s)
	}
	data, err := json.Marshal(v)
	if err != nil {
		return binding{}, err
	}
	return binding{kind: bindingConst, value: string(data)}, nil
}

func asFuncPair(v any) (getter, setter any, ok bool) {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Array && rv.Kind() != reflect.Slice {
		return nil, nil, false
	}
	if rv.Len() != 2 {
		return nil, nil, false
	}
	g, s := rv.Index(0), rv.Index(1)
	if g.Kind() == reflect.Interface {
		g = g.Elem()
	}
	if s.Kind() == reflect.Interface {
		s = s.Elem()
	}
	if !g.IsValid() || !s.IsValid() ||
		g.Kind() != reflect.Func || s.Kind() != reflect.Func {
		return nil, nil, false
	}
	if g.IsNil() || s.IsNil() {
		return nil, nil, false
	}
	return g.Interface(), s.Interface(), true
}

func newAccessorBinding(getter, setter any) (binding, error) {
	b := binding{kind: bindingAccessor}
	if getter != nil {
		g, err := wrapBinding(getter)
		if err != nil {
			return binding{}, fmt.Errorf("accessor getter: %w", err)
		}
		gv := reflect.ValueOf(getter).Type()
		if gv.NumIn() != 0 && !gv.IsVariadic() {
			return binding{}, errors.New("accessor getter must take no arguments")
		}
		b.fn = g
	}
	if setter != nil {
		s, err := wrapBinding(setter)
		if err != nil {
			return binding{}, fmt.Errorf("accessor setter: %w", err)
		}
		sv := reflect.ValueOf(setter).Type()
		if sv.NumIn() != 1 || sv.IsVariadic() {
			return binding{}, errors.New("accessor setter must take exactly one argument")
		}
		b.set = s
	}
	if b.fn == nil && b.set == nil {
		return binding{}, errors.New("accessor binding needs a getter, a setter, or both")
	}
	return b, nil
}

func accessorGetterKey(name string) string { return name + "\x00get" }

func accessorSetterKey(name string) string { return name + "\x00set" }

func isAccessorSlot(name string) bool {
	return strings.HasSuffix(name, "\x00get") || strings.HasSuffix(name, "\x00set")
}

func validateBindingName(name string) error {
	if name == "" {
		return errors.New("binding name must not be empty")
	}
	if strings.ContainsRune(name, 0) {
		return errors.New("binding name must not contain NUL")
	}
	for _, seg := range strings.Split(name, ".") {
		if seg == "" {
			return fmt.Errorf("binding name %q must not have empty dot segments", name)
		}
		if strings.IndexFunc(seg, unicode.IsSpace) >= 0 {
			return fmt.Errorf("binding name %q must not contain whitespace", name)
		}
	}
	return nil
}

func newBindings(name string, vals ...any) ([]binding, error) {
	if err := validateBindingName(name); err != nil {
		return nil, err
	}
	var entry binding
	var err error
	switch len(vals) {
	case 1:
		entry, err = newBinding(vals[0])
	case 2:
		entry, err = newAccessorBinding(vals[0], vals[1])
	default:
		return nil, fmt.Errorf("Bind expects one value or a (getter, setter) pair, got %d values", len(vals))
	}
	if err != nil {
		return nil, err
	}
	entry.name = name
	if entry.kind != bindingAccessor {
		return []binding{entry}, nil
	}
	out := []binding{entry}
	if entry.fn != nil {
		out = append(out, binding{name: accessorGetterKey(name), kind: bindingFunc, fn: entry.fn})
	}
	if entry.set != nil {
		out = append(out, binding{name: accessorSetterKey(name), kind: bindingFunc, fn: entry.set})
	}
	return out, nil
}

// wrapBinding adapts an arbitrary Go function into the bridge's uniform
// (id, params) -> (any, error) form: JSON arguments are decoded per parameter
// and the return value is normalised to none / value / error / value+error.
// params is passed as json.RawMessage straight from the message decode, so a
// call never copies its argument payload to a string and back.
//
//nolint:cyclop,funlen // reflection over the caller's signature is inherently branchy; splitting it would scatter the single validation path.
func wrapBinding(f any) (func(id string, params json.RawMessage) (any, error), error) {
	v := reflect.ValueOf(f)
	if v.Kind() != reflect.Func {
		return nil, errors.New("only functions can be bound")
	}

	funcType := v.Type()
	outCount := funcType.NumOut()
	if outCount > 2 {
		return nil, errors.New("function may only return a value or value+error")
	}

	numIn := funcType.NumIn()
	isVariadic := funcType.IsVariadic()
	inTypes := make([]reflect.Type, numIn)
	for i := range numIn {
		inTypes[i] = funcType.In(i)
	}

	var returnsError bool
	switch outCount {
	case 1:
		if funcType.Out(0).Implements(errInterface) {
			returnsError = true
		}
	case 2:
		if !funcType.Out(1).Implements(errInterface) {
			return nil, errors.New("second return value must implement error")
		}
	}

	fn := func(_ string, req json.RawMessage) (any, error) {
		var rawArgs []json.RawMessage
		err := json.Unmarshal(req, &rawArgs)
		if err != nil {
			return nil, err
		}
		if (!isVariadic && len(rawArgs) != numIn) || (isVariadic && len(rawArgs) < numIn-1) {
			return nil, errors.New("function arguments mismatch")
		}

		args := make([]reflect.Value, len(rawArgs))
		for i := range rawArgs {
			var argVal reflect.Value
			if isVariadic && i >= numIn-1 {
				argVal = reflect.New(inTypes[numIn-1].Elem())
			} else {
				argVal = reflect.New(inTypes[i])
			}
			err = json.Unmarshal(rawArgs[i], argVal.Interface())
			if err != nil {
				return nil, err
			}
			args[i] = argVal.Elem()
		}

		res := v.Call(args)

		switch outCount {
		case 0:
			return nil, nil //nolint:nilnil // a nil value with a nil error is the "no result" contract the bridge marshals.
		case 1:
			if returnsError {
				if isNilErrorValue(res[0]) {
					return nil, nil //nolint:nilnil // an error-only function returning nil means "no error".
				}
				return nil, res[0].Interface().(error)
			}
			return res[0].Interface(), nil
		case 2:
			var err error
			if !isNilErrorValue(res[1]) {
				err = res[1].Interface().(error)
			}
			return res[0].Interface(), err
		default:
			panic("unreachable")
		}
	}

	return fn, nil
}

// isNilErrorValue reports whether a reflected error return is nil, including a
// typed-nil pointer/interface stored in an error slot — which a plain
// Interface() != nil check would miss and turn into a spurious non-nil error.
func isNilErrorValue(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer, reflect.Func, reflect.Slice, reflect.Map, reflect.Chan:
		return v.IsNil()
	default:
		return v.IsZero()
	}
}

type stagedBind struct {
	name    string
	entries []binding
}

func stageBindings(batch []bindItem) ([]stagedBind, []binding, error) {
	prepared := make([]stagedBind, 0, len(batch))
	var live []binding
	for _, req := range batch {
		entries, err := newBindings(req.name, req.vals...)
		if err != nil {
			return nil, nil, err
		}
		prepared = append(prepared, stagedBind{name: req.name, entries: entries})
		for _, e := range entries {
			if e.kind == bindingFunc && isAccessorSlot(e.name) {
				continue
			}
			live = append(live, e)
		}
	}
	return prepared, live, nil
}

func replaceBindings(m map[string]binding, entries []binding) {
	if len(entries) == 0 {
		return
	}
	page := entries[0].name
	for _, old := range []string{page, accessorGetterKey(page), accessorSetterKey(page)} {
		delete(m, old)
	}
	for _, e := range entries {
		m[e.name] = e
	}
}

type bindFailureReport struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

func reportBindFailure(params json.RawMessage) {
	var reports []bindFailureReport
	if err := json.Unmarshal(params, &reports); err != nil || len(reports) == 0 {
		return
	}
	r := reports[0]
	log.Printf("appkit: live bind/unbind of %q failed on the page: %s", r.Name, r.Error)
}

// workQueue runs submitted tasks one at a time, in submission order. A single
// reusable worker drains the queue instead of spawning a goroutine (and a
// completion channel) per call, so a burst of page->Go calls churns no
// goroutines while keeping the serial ordering contract.
type workQueue struct {
	mu     sync.Mutex
	tasks  []func()
	worker bool
}

// maxQueuedCalls bounds the pending page->Go queue so a flood cannot grow
// memory without bound; calls past the cap are rejected instead of queued.
const maxQueuedCalls = 4096

func (q *workQueue) do(fn func()) bool {
	q.mu.Lock()
	if len(q.tasks) >= maxQueuedCalls {
		q.mu.Unlock()
		return false
	}
	q.tasks = append(q.tasks, fn)
	if !q.worker {
		q.worker = true
		go q.drain()
	}
	q.mu.Unlock()
	return true
}

func (q *workQueue) drain() {
	for {
		q.mu.Lock()
		if len(q.tasks) == 0 {
			q.worker = false
			q.tasks = nil // drop the backing array and its function references
			q.mu.Unlock()
			return
		}
		fn := q.tasks[0]
		q.tasks[0] = nil
		q.tasks = q.tasks[1:]
		// Compact when the backing array is mostly unused so a past burst does
		// not pin its peak allocation for the life of the queue.
		if cap(q.tasks) > 64 && len(q.tasks)*2 < cap(q.tasks) {
			compacted := make([]func(), len(q.tasks))
			copy(compacted, q.tasks)
			q.tasks = compacted
		}
		q.mu.Unlock()
		fn()
	}
}

type bindSink interface {
	Bind(name string, vals ...any) error
}

type bindBatchSink interface {
	BindBatch(batch []bindItem) error
}

type bindItem struct {
	name string
	vals []any
}

func bindSingle(w bindSink, name string, v any) ([]string, error) {
	if w == nil {
		return nil, fmt.Errorf("appkit: Bind requires a non-nil View")
	}
	if v == nil {
		return nil, fmt.Errorf("appkit: Bind requires a non-nil value")
	}
	if err := w.Bind(name, v); err != nil {
		return nil, fmt.Errorf("binding %s: %w", name, err)
	}
	return []string{name}, nil
}

// applyBindings installs the merged binding set on w: App.Bind first, then
// View.Bind (which overrides same-named entries, and unbinds with a nil value).
func applyBindings(w bindSink, appBinds, viewBinds map[string]any) error {
	binds, unbinds, err := planBindings(appBinds, viewBinds, eventsGlobalNameFor(w))
	if err != nil {
		return err
	}
	if ss, ok := w.(interface{ securityPolicy() *viewSecurity }); ok {
		binds, unbinds = filterBindingsForSecurity(ss.securityPolicy(), binds, unbinds)
	}
	if len(binds) > 0 {
		if bw, ok := w.(bindBatchSink); ok {
			if err := bw.BindBatch(binds); err != nil {
				return err
			}
		} else {
			for _, r := range binds {
				if _, err := bindSingle(w, r.name, r.vals[0]); err != nil {
					return err
				}
			}
		}
	}
	for _, name := range unbinds {
		u, ok := w.(interface{ Unbind(string) error })
		if !ok {
			return fmt.Errorf("appkit: unbinding %s: engine cannot unbind", name)
		}
		if err := u.Unbind(name); err != nil {
			return fmt.Errorf("appkit: unbinding %s: %w", name, err)
		}
	}
	return nil
}

// planBindings validates every name and returns the ordered installs and
// unbinds. Order is deterministic (sorted names, App.Bind before View.Bind) so
// the page never depends on Go map iteration order.
func planBindings(appBinds, viewBinds map[string]any, eventsGlobal string) (binds []bindItem, unbinds []string, err error) {
	final := make(map[string]bool, len(appBinds)+len(viewBinds))
	check := func(name string) error {
		if err := validateBindingName(name); err != nil {
			return err
		}
		return checkBindTarget(name, eventsGlobal)
	}
	for _, name := range sortedKeys(appBinds) {
		v := appBinds[name]
		if v == nil {
			continue
		}
		if err := check(name); err != nil {
			return nil, nil, err
		}
		binds = append(binds, bindItem{name: name, vals: []any{v}})
		final[name] = true
	}
	for _, name := range sortedKeys(viewBinds) {
		v := viewBinds[name]
		if v == nil {
			if appBinds[name] == nil {
				continue
			}
			if err := validateBindingName(name); err != nil {
				return nil, nil, err
			}
			unbinds = append(unbinds, name)
			delete(final, name)
			continue
		}
		if err := check(name); err != nil {
			return nil, nil, err
		}
		binds = append(binds, bindItem{name: name, vals: []any{v}})
		final[name] = true
	}
	if err := checkNestedBindNames(final); err != nil {
		return nil, nil, err
	}
	return binds, unbinds, nil
}

func checkBindTarget(name, eventsGlobal string) error {
	top := name
	if i := strings.IndexByte(name, '.'); i >= 0 {
		top = name[:i]
	}
	if top == "__webview__" || strings.HasPrefix(top, "__appkit") {
		return fmt.Errorf("appkit: binding name %q is reserved for appkit's internal page API", name)
	}
	if top == eventsGlobal {
		return fmt.Errorf("appkit: binding name %q would replace the page's events API (window.%s)", name, eventsGlobal)
	}
	if reservedWindowNames[top] {
		return fmt.Errorf("appkit: binding name %q would replace the page's own window.%s", name, top)
	}
	return nil
}

func checkNestedBindNames(names map[string]bool) error {
	keys := make([]string, 0, len(names))
	for name := range names {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for i := 1; i < len(keys); i++ {
		if strings.HasPrefix(keys[i], keys[i-1]+".") {
			return fmt.Errorf("appkit: binding names %q and %q collide: %q is nested under %q, and a leaf and its namespace cannot both be bound", keys[i], keys[i-1], keys[i], keys[i-1])
		}
	}
	return nil
}

var reservedWindowNames = map[string]bool{
	"close": true, "open": true, "name": true, "top": true, "parent": true,
	"self": true, "frames": true, "length": true, "status": true, "location": true,
	"history": true, "navigator": true, "document": true, "screen": true, "origin": true,
	"devicePixelRatio": true, "alert": true, "confirm": true, "prompt": true, "print": true,
	"fetch": true, "crypto": true, "localStorage": true, "sessionStorage": true, "indexedDB": true,
	"postMessage": true, "addEventListener": true, "removeEventListener": true,
	"requestAnimationFrame": true, "setTimeout": true, "setInterval": true,
	"clearTimeout": true, "clearInterval": true, "getComputedStyle": true, "matchMedia": true,
	// Prototype-pollution and global-shadowing hazards: a leaf in this set could
	// otherwise mutate window's prototype (__proto__), clobber a built-in the
	// page or a library relies on, or shadow the global object itself.
	"__proto__": true, "constructor": true, "prototype": true, "window": true,
	"globalThis": true, "undefined": true, "NaN": true, "Infinity": true, "eval": true,
	"Function": true, "Object": true, "Array": true, "JSON": true, "Math": true,
	"Date": true, "RegExp": true, "Promise": true, "Symbol": true, "Reflect": true,
	"Proxy": true, "WebAssembly": true, "WebSocket": true, "URL": true,
	"URLSearchParams": true, "TextEncoder": true, "TextDecoder": true, "atob": true,
	"btoa": true, "performance": true, "console": true, "structuredClone": true,
	"queueMicrotask": true, "Intl": true, "Map": true, "Set": true, "WeakMap": true,
	"WeakSet": true, "BigInt": true, "Event": true, "EventTarget": true, "Blob": true,
	"File": true, "FileReader": true, "FormData": true, "Headers": true, "Request": true,
	"Response": true, "AbortController": true, "DOMException": true, "Image": true,
	"Audio": true, "Worker": true, "BroadcastChannel": true, "innerWidth": true,
	"innerHeight": true, "outerWidth": true, "outerHeight": true, "scrollX": true,
	"scrollY": true, "scrollTo": true, "scrollBy": true, "isSecureContext": true,
	"crossOriginIsolated": true, "visualViewport": true, "frameElement": true,
	// Object.prototype methods are inherited by window; shadowing them can
	// break libraries that call them on any object.
	"toString": true, "toLocaleString": true, "valueOf": true, "hasOwnProperty": true,
	"isPrototypeOf": true, "propertyIsEnumerable": true, "__defineGetter__": true,
	"__defineSetter__": true, "__lookupGetter__": true, "__lookupSetter__": true,
}

func eventsGlobalNameFor(w bindSink) string {
	if g, ok := w.(eventsGlobalNamer); ok {
		return g.eventsGlobalName()
	}
	return "events"
}

func cloneBinds(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Bind installs name (a dotted path) with the given value, replacing any
// previous binding of that name.
func (w *webview) Bind(name string, vals ...any) error {
	return w.BindBatch([]bindItem{{name: name, vals: vals}})
}

func (w *webview) bindingEntries() []binding {
	entries := make([]binding, 0, len(w.bindings))
	for _, e := range w.bindings {
		if e.kind == bindingFunc && isAccessorSlot(e.name) {
			continue
		}
		entries = append(entries, e)
	}
	return entries
}

func (w *webview) eventsGlobalName() string { return w.eventsGlobal }

// --- argument scope validation ---

type scopeSpec struct {
	pathArgs []int
	urlArgs  []int
}

var (
	scopeMu       sync.RWMutex
	scopeRegistry = map[string]scopeSpec{}
)

// RegisterScope declares which arguments of the named binding are path-shaped
// or URL-shaped, so a strict view's capability scopes are checked before the
// handler runs. Call it before App.Show. Bindings without a registered scope
// are gated by name only.
func RegisterScope(name string, pathArgs, urlArgs []int) {
	scopeMu.Lock()
	scopeRegistry[name] = scopeSpec{
		pathArgs: append([]int(nil), pathArgs...),
		urlArgs:  append([]int(nil), urlArgs...),
	}
	scopeMu.Unlock()
}

// checkScope validates the declared path/URL arguments of a binding against
// the calling view's capability grants. It is a no-op for non-strict views and
// for bindings without a registered scope.
func (w *webview) checkScope(name string, params json.RawMessage) error {
	if w.security == nil || !w.security.strict {
		return nil
	}
	base := bindingBaseName(name)
	scopeMu.RLock()
	spec, ok := scopeRegistry[base]
	scopeMu.RUnlock()
	if !ok || (len(spec.pathArgs) == 0 && len(spec.urlArgs) == 0) {
		return nil
	}
	var args []json.RawMessage
	if err := json.Unmarshal(params, &args); err != nil {
		return fmt.Errorf("appkit: scope check for %q: %w", name, err)
	}
	grants := w.security.grantsFor(base)
	if len(grants) == 0 {
		return fmt.Errorf("appkit: scope denied for %q: no matching permission grant", name)
	}
	for _, idx := range spec.pathArgs {
		value, err := scopeArgString(args, idx)
		if err != nil {
			return fmt.Errorf("appkit: scope check for %q: %w", name, err)
		}
		if !scopeAllows(grants, value, false, w.security.appName) {
			return fmt.Errorf("appkit: scope denied for %q argument %d", name, idx)
		}
	}
	for _, idx := range spec.urlArgs {
		value, err := scopeArgString(args, idx)
		if err != nil {
			return fmt.Errorf("appkit: scope check for %q: %w", name, err)
		}
		if !scopeAllows(grants, value, true, w.security.appName) {
			return fmt.Errorf("appkit: scope denied for %q argument %d", name, idx)
		}
	}
	return nil
}

// bindingBaseName strips the internal accessor slot suffix (\x00get/\x00set)
// so scope and capability lookups use the page-facing binding name.
func bindingBaseName(name string) string {
	if i := strings.IndexByte(name, 0); i >= 0 {
		return name[:i]
	}
	return name
}

func scopeArgString(args []json.RawMessage, idx int) (string, error) {
	if idx < 0 || idx >= len(args) {
		return "", fmt.Errorf("missing argument %d", idx)
	}
	var s string
	if err := json.Unmarshal(args[idx], &s); err != nil {
		return "", fmt.Errorf("argument %d must be a string", idx)
	}
	return s, nil
}

func scopeAllows(grants []PermissionGrant, value string, isURL bool, appName string) bool {
	for _, g := range grants {
		if grantAllows(g, value, isURL, appName) {
			return true
		}
	}
	return false
}

func grantAllows(g PermissionGrant, value string, isURL bool, appName string) bool {
	if isURL {
		return grantAllowsURL(g, value)
	}
	return grantAllowsPath(g, value, appName)
}

func grantAllowsURL(g PermissionGrant, value string) bool {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	for _, pat := range g.Deny {
		if matchURLPattern(string(pat), u) {
			return false
		}
	}
	if len(g.Allow) == 0 {
		return true
	}
	for _, pat := range g.Allow {
		if matchURLPattern(string(pat), u) {
			return true
		}
	}
	return false
}

func grantAllowsPath(g PermissionGrant, value, appName string) bool {
	target, err := resolveScopePath(value)
	if err != nil {
		return false
	}
	target = filepath.ToSlash(target)
	vars := scopeVars(appName)
	matches := func(pat ScopeGlob) bool {
		expanded, ok := expandScopeVars(string(pat), vars)
		if !ok {
			return false
		}
		glob, err := resolveScopePath(expanded)
		if err != nil {
			return false
		}
		return matchPathGlob(filepath.ToSlash(glob), target)
	}
	for _, pat := range g.Deny {
		if matches(pat) {
			return false
		}
	}
	if len(g.Allow) == 0 {
		return true
	}
	for _, pat := range g.Allow {
		if matches(pat) {
			return true
		}
	}
	return false
}

// scopeVars resolves the $VAR prefixes accepted in path scope globs.
func scopeVars(appName string) map[string]string {
	home, _ := os.UserHomeDir()
	cfg, _ := os.UserConfigDir()
	cache, _ := os.UserCacheDir()
	appDir := slugifyAutostart(appName)
	if appDir == "" {
		appDir = "appkit"
	}
	if cfg == "" {
		cfg = home
	}
	if cache == "" {
		cache = os.TempDir()
	}
	appRoot := filepath.Join(cfg, appDir)
	return map[string]string{
		"HOME":         home,
		"TMP":          os.TempDir(),
		"APPCONFIG":    appRoot,
		"APPLOCALDATA": appRoot,
		"APPDATA":      appRoot,
		"APPCACHE":     filepath.Join(cache, appDir),
	}
}

func expandScopeVars(pat string, vars map[string]string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(pat); {
		if pat[i] != '$' {
			b.WriteByte(pat[i])
			i++
			continue
		}
		j := i + 1
		for j < len(pat) && (pat[j] == '_' || (pat[j] >= 'A' && pat[j] <= 'Z') || (pat[j] >= '0' && pat[j] <= '9')) {
			j++
		}
		if j == i+1 {
			b.WriteByte('$')
			i++
			continue
		}
		val, ok := vars[pat[i+1:j]]
		if !ok || val == "" {
			return "", false
		}
		b.WriteString(val)
		i = j
	}
	return b.String(), true
}

// matchPathGlob matches a slash-separated path against a glob where ** matches
// any number of segments and each other segment uses path.Match semantics.
//
// The ** branch uses recursive backtracking (worst-case O(n^2)); scope globs are
// short and developer-defined (never page-controlled), so this is bounded in
// practice and not memoized.
func matchPathGlob(pattern, target string) bool {
	return matchGlobSegments(strings.Split(pattern, "/"), strings.Split(target, "/"))
}

func matchGlobSegments(pat, target []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for len(pat) > 1 && pat[1] == "**" {
				pat = pat[1:]
			}
			if len(pat) == 1 {
				return true
			}
			for i := 0; i <= len(target); i++ {
				if matchGlobSegments(pat[1:], target[i:]) {
					return true
				}
			}
			return false
		}
		if len(target) == 0 {
			return false
		}
		ok, err := path.Match(pat[0], target[0])
		if err != nil || !ok {
			return false
		}
		pat, target = pat[1:], target[1:]
	}
	return len(target) == 0
}

func matchURLPattern(pattern string, u *url.URL) bool {
	pu, err := url.Parse(pattern)
	if err != nil || pu.Host == "" {
		return false
	}
	if !strings.EqualFold(pu.Scheme, u.Scheme) {
		return false
	}
	if !matchHostGlob(strings.ToLower(pu.Hostname()), strings.ToLower(u.Hostname())) {
		return false
	}
	if normalizedPort(pu.Scheme, pu.Port()) != normalizedPort(u.Scheme, u.Port()) {
		return false
	}
	pPath := pu.Path
	if pPath == "" {
		pPath = "/**"
	}
	cPath := u.Path
	if cPath == "" {
		cPath = "/"
	}
	return matchPathGlob(pPath, cPath)
}

// normalizedPort collapses an explicit default port (80 for http, 443 for
// https) to the empty string so a pattern with or without the default port
// compares equal to a URL with or without it.
func normalizedPort(scheme, port string) string {
	if (strings.EqualFold(scheme, "http") && port == "80") ||
		(strings.EqualFold(scheme, "https") && port == "443") {
		return ""
	}
	return port
}

// resolveScopePath resolves symlinks on the longest existing prefix of p and
// preserves any non-existent or glob suffix. Comparing a path and its scope
// glob in the same canonical space stops a symlink inside an allowed directory
// from escaping the scope.
func resolveScopePath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved, nil
	}
	dir := clean
	var suffix []string
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			out := dir
			for i := len(suffix) - 1; i >= 0; i-- {
				out = filepath.Join(out, suffix[i])
			}
			return out, nil
		}
		suffix = append(suffix, filepath.Base(dir))
		dir = parent
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			out := resolved
			for i := len(suffix) - 1; i >= 0; i-- {
				out = filepath.Join(out, suffix[i])
			}
			return out, nil
		}
	}
}

func matchHostGlob(pattern, host string) bool {
	ps := strings.Split(pattern, ".")
	hs := strings.Split(host, ".")
	if len(ps) != len(hs) {
		return false
	}
	for i := range ps {
		ok, err := path.Match(ps[i], hs[i])
		if err != nil || !ok {
			return false
		}
	}
	return true
}

func validateScopeGlob(g ScopeGlob) error {
	s := string(g)
	if s == "" || strings.ContainsAny(s, "\x00\r\n") {
		return fmt.Errorf("invalid scope glob %q", s)
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("invalid URL scope glob %q", s)
		}
		for _, seg := range strings.Split(u.Hostname(), ".") {
			if _, err := path.Match(seg, "x"); err != nil {
				return fmt.Errorf("invalid URL scope glob %q: %w", s, err)
			}
		}
		for _, seg := range strings.Split(u.Path, "/") {
			if seg == "**" {
				continue
			}
			if _, err := path.Match(seg, "x"); err != nil {
				return fmt.Errorf("invalid URL scope glob %q: %w", s, err)
			}
		}
		return nil
	}
	for _, seg := range strings.Split(filepath.ToSlash(s), "/") {
		if seg == "**" {
			continue
		}
		if _, err := path.Match(seg, "x"); err != nil {
			return fmt.Errorf("invalid scope glob %q: %w", s, err)
		}
	}
	return nil
}
