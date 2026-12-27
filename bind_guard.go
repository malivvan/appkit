package appkit

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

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
	abs, err := filepath.Abs(value)
	if err != nil {
		return false
	}
	target := filepath.ToSlash(filepath.Clean(abs))
	vars := scopeVars(appName)
	matches := func(pat ScopeGlob) bool {
		expanded, ok := expandScopeVars(string(pat), vars)
		if !ok {
			return false
		}
		glob := filepath.ToSlash(filepath.Clean(expanded))
		return matchPathGlob(glob, target)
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
	appDir := strings.TrimSpace(appName)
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
	pPort := pu.Port()
	cPort := u.Port()
	if pPort == "" {
		defaultPort := (strings.EqualFold(u.Scheme, "http") && cPort == "80") ||
			(strings.EqualFold(u.Scheme, "https") && cPort == "443")
		if cPort != "" && !defaultPort {
			return false
		}
	} else if pPort != cPort {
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
