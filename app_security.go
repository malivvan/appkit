package appkit

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
)

// Security configures appkit's optional hardening surface: a production
// Content-Security-Policy, a default-deny per-window capability model, a
// native navigation/origin policy, declared argument scopes, a per-view bridge
// session token, and a minimum WebView engine version. The zero value
// preserves appkit's original behaviour (every App.Bind entry available to
// every view, no navigation policy, no CSP); set Strict to enable the
// capability model.
type Security struct {
	// Strict switches on the default-deny capability model. A view whose
	// Label matches no capability has no bindings and no events bridge.
	// Navigation to foreign origins revokes the view's bridge while Strict is
	// true.
	Strict bool

	// CSP is the production Content-Security-Policy value served to the page.
	// Empty disables CSP.
	CSP string

	// DevCSP replaces CSP while Debug is enabled, so development builds may
	// relax directives without weakening release builds.
	DevCSP string

	// AllowedOrigins are additional origins (scheme://host[:port]) that may be
	// opened from the page. Navigation to them is cancelled in the privileged
	// view and handed to the system browser instead.
	AllowedOrigins []string

	// Capabilities grant bindings to window labels. Consulted only when Strict
	// is true.
	Capabilities []Capability

	// MinWebViewVersion is the minimum WebView engine version accepted at
	// start (dotted numeric, e.g. "120.0.0"). Platforms that cannot report
	// their engine version skip the check.
	MinWebViewVersion string
}

// Capability grants permissions to the views whose Label matches one of the
// Windows glob patterns (e.g. "main", "settings-*", "*"). Platforms optionally
// restricts the capability to runtime.GOOS values.
type Capability struct {
	Windows     []string
	Permissions []PermissionGrant
	Platforms   []string
}

// PermissionGrant grants one binding name (a dotted binding name, "*" for all
// bindings, or "events" for the events bridge) with optional path/URL scope
// globs. Deny patterns win over Allow patterns; an empty Allow with a
// non-empty Deny means "everything except Deny".
type PermissionGrant struct {
	Identifier string
	Allow      []ScopeGlob
	Deny       []ScopeGlob
}

// ScopeGlob is a path or URL pattern used by PermissionGrant. Path patterns
// support $VARS ($APPCONFIG, $APPLOCALDATA, $APPDATA, $APPCACHE, $HOME, $TMP)
// and glob segments (* within a segment, ** across directories). URL patterns
// are scheme://host[:port]/path with wildcards in host labels and path
// segments.
type ScopeGlob string

const scopeEventsIdentifier = "events"

// viewSecurity is the immutable security policy resolved for one view when it
// is shown. bridgeOn is the only mutable field: it is set to false when
// navigation to a disallowed origin revokes the bridge.
type viewSecurity struct {
	label          string
	strict         bool
	csp            string
	appName        string
	allowedOrigins map[string]bool
	grants         map[string][]PermissionGrant
	session        string
	bridgeOn       atomic.Bool
}

// resolveViewSecurity validates the app's Security config and resolves the
// policy for one view: its label, effective CSP, allowed external origins,
// capability grants, and a fresh session token.
func resolveViewSecurity(cfg *appSetup, view *View, index uint64) (*viewSecurity, error) {
	sec := cfg.Security
	if err := validateSecurity(sec); err != nil {
		return nil, fmt.Errorf("appkit: security: %w", err)
	}
	if err := validateEventsGlobal(cfg.Events); err != nil {
		return nil, fmt.Errorf("appkit: security: %w", err)
	}
	label := strings.TrimSpace(view.Label)
	if label == "" {
		label = "view-" + strconv.FormatUint(index, 10)
	}
	token, err := randomSessionToken()
	if err != nil {
		return nil, fmt.Errorf("appkit: security: session token: %w", err)
	}
	vs := &viewSecurity{
		label:          label,
		strict:         sec.Strict,
		csp:            sec.CSP,
		appName:        cfg.Name,
		allowedOrigins: make(map[string]bool, len(sec.AllowedOrigins)),
		grants:         make(map[string][]PermissionGrant),
		session:        token,
	}
	vs.bridgeOn.Store(true)
	if cfg.Debug && sec.DevCSP != "" {
		vs.csp = sec.DevCSP
	}
	for _, raw := range sec.AllowedOrigins {
		if origin, err := normalizeOrigin(raw); err == nil {
			vs.allowedOrigins[origin] = true
		}
	}
	for _, cap := range sec.Capabilities {
		if !capabilityMatches(cap, label, runtime.GOOS) {
			continue
		}
		for _, grant := range cap.Permissions {
			key := grant.Identifier
			if key == scopeEventsIdentifier {
				key = eventsBindName
			}
			vs.grants[key] = append(vs.grants[key], grant)
		}
	}
	return vs, nil
}

func (vs *viewSecurity) allows(name string) bool {
	if vs == nil || !vs.strict {
		return true
	}
	if _, ok := vs.grants["*"]; ok {
		return true
	}
	_, ok := vs.grants[name]
	return ok
}

func (vs *viewSecurity) grantsFor(name string) []PermissionGrant {
	if vs == nil {
		return nil
	}
	out := make([]PermissionGrant, 0, len(vs.grants[name])+len(vs.grants["*"]))
	out = append(out, vs.grants[name]...)
	out = append(out, vs.grants["*"]...)
	return out
}

func (vs *viewSecurity) eventsAllowed() bool {
	if vs == nil || !vs.strict {
		return true
	}
	return vs.allows(eventsBindName)
}

// filterBindingsForSecurity drops bindings a strict view's capabilities do not
// grant, so they are never installed into that view's page at all.
func filterBindingsForSecurity(vs *viewSecurity, binds []bindItem, unbinds []string) ([]bindItem, []string) {
	if vs == nil || !vs.strict {
		return binds, unbinds
	}
	keptBinds := make([]bindItem, 0, len(binds))
	for _, b := range binds {
		if vs.allows(b.name) {
			keptBinds = append(keptBinds, b)
		}
	}
	keptUnbinds := make([]string, 0, len(unbinds))
	for _, name := range unbinds {
		if vs.allows(name) {
			keptUnbinds = append(keptUnbinds, name)
		}
	}
	return keptBinds, keptUnbinds
}

// --- shared webview security methods ----------------------------------------

func (w *webview) securityPolicy() *viewSecurity { return w.security }

func (w *webview) sessionToken() string {
	if w.security == nil {
		return ""
	}
	return w.security.session
}

// bridgeAllowed reports whether page->Go calls are permitted for this view.
func (w *webview) bridgeAllowed() bool {
	if w.security == nil || !w.security.strict {
		return true
	}
	return w.security.bridgeOn.Load()
}

// revokeBridge disables the page->Go bridge for this view and clears every
// installed binding and Go-side event subscription.
func (w *webview) revokeBridge() {
	if w.security == nil {
		return
	}
	w.security.bridgeOn.Store(false)
	w.mu.Lock()
	w.bindings = map[string]binding{}
	w.events = nil
	w.mu.Unlock()
}

func (w *webview) sessionOK(session string) bool {
	if w.security == nil || w.security.session == "" {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(session), []byte(w.security.session)) == 1
}

// authorizeBind rejects a live binding install the view's capability does not
// grant.
func (w *webview) authorizeBind(name string) error {
	if w.security == nil || !w.security.strict {
		return nil
	}
	if !w.security.allows(name) {
		return fmt.Errorf("appkit: binding %q is not permitted for this view", name)
	}
	return nil
}

type navDecision uint8

const (
	navAllow navDecision = iota
	navBlock
	navBlockRevoke
)

// openExternalURL hands an allow-listed external origin to the system browser.
// It is a variable so tests can observe the call without launching a browser.
var openExternalURL = openURL

// decideNavigation applies the view's navigation policy: content origins are
// allowed in place; allow-listed external origins are opened externally and
// cancelled; anything else (including javascript:/data: top-level navigation)
// is cancelled and revokes the bridge.
func (w *webview) decideNavigation(rawURL string) navDecision {
	if w.security == nil || !w.security.strict {
		return navAllow
	}
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || rawURL == "about:blank" {
		return navAllow
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" {
		w.revokeBridge()
		return navBlockRevoke
	}
	switch strings.ToLower(u.Scheme) {
	case "javascript", "data":
		w.revokeBridge()
		return navBlockRevoke
	}
	if w.isContentURL(rawURL) {
		return navAllow
	}
	if origin := originOf(rawURL); origin != "" && w.security.allowedOrigins[origin] {
		_ = openExternalURL(rawURL)
		return navBlock
	}
	w.revokeBridge()
	return navBlockRevoke
}

// allowNavigation reports whether a navigation to rawURL may proceed in place.
// Engines call it from their native navigation-policy hooks.
func (w *webview) allowNavigation(rawURL string, _ bool) bool {
	return w.decideNavigation(rawURL) == navAllow
}

// isContentURL reports whether rawURL belongs to the view's own content
// origin. A scheme-only contentOrigin ("app://") matches any URL of that
// scheme, because the scheme handler is the only provider of those documents.
func (w *webview) isContentURL(raw string) bool {
	origin := strings.ToLower(w.contentOrigin)
	if origin == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return false
	}
	if strings.HasSuffix(origin, "://") {
		return strings.EqualFold(u.Scheme, strings.TrimSuffix(origin, "://"))
	}
	return originOf(raw) == origin
}

// originOf returns the normalized scheme://host[:port] origin of raw, or "" if
// raw has no host. Default ports are omitted.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}

func normalizeOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid origin %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("origin %q must use http or https", raw)
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("origin %q must be scheme://host[:port]", raw)
	}
	return originOf(raw), nil
}

func capabilityMatches(cap Capability, label, goos string) bool {
	if len(cap.Platforms) > 0 {
		ok := false
		for _, p := range cap.Platforms {
			if p == goos {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	for _, glob := range cap.Windows {
		if matched, err := path.Match(glob, label); err == nil && matched {
			return true
		}
	}
	return false
}

func validateSecurity(sec Security) error {
	if strings.ContainsAny(sec.CSP, "\r\n\x00") || strings.ContainsAny(sec.DevCSP, "\r\n\x00") {
		return errors.New("CSP must not contain line breaks or NUL")
	}
	for _, raw := range sec.AllowedOrigins {
		if _, err := normalizeOrigin(raw); err != nil {
			return fmt.Errorf("AllowedOrigins: %w", err)
		}
	}
	for i, cap := range sec.Capabilities {
		if err := validateCapability(cap); err != nil {
			return fmt.Errorf("capability %d: %w", i, err)
		}
	}
	if sec.MinWebViewVersion != "" {
		if _, err := parseVersionParts(sec.MinWebViewVersion); err != nil {
			return fmt.Errorf("MinWebViewVersion: %w", err)
		}
	}
	return nil
}

func validateCapability(cap Capability) error {
	if len(cap.Windows) == 0 {
		return errors.New("no Windows globs")
	}
	for _, glob := range cap.Windows {
		if glob == "" {
			return errors.New("empty window glob")
		}
		if _, err := path.Match(glob, "view"); err != nil {
			return fmt.Errorf("invalid window glob %q: %w", glob, err)
		}
	}
	for _, p := range cap.Platforms {
		if !knownPlatform(p) {
			return fmt.Errorf("unknown platform %q", p)
		}
	}
	for j, g := range cap.Permissions {
		if err := validatePermissionGrant(g); err != nil {
			return fmt.Errorf("permission %d: %w", j, err)
		}
	}
	return nil
}

func knownPlatform(p string) bool {
	switch p {
	case "linux", "darwin", "windows", "freebsd", "netbsd", "android":
		return true
	}
	return false
}

func validatePermissionGrant(g PermissionGrant) error {
	switch g.Identifier {
	case "":
		return errors.New("empty identifier")
	case "*", scopeEventsIdentifier, eventsBindName:
	default:
		if err := validateBindingName(g.Identifier); err != nil {
			return err
		}
	}
	for _, sc := range g.Allow {
		if err := validateScopeGlob(sc); err != nil {
			return err
		}
	}
	for _, sc := range g.Deny {
		if err := validateScopeGlob(sc); err != nil {
			return err
		}
	}
	return nil
}

func randomSessionToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// Fail closed: a predictable fallback token would weaken the bridge's
		// per-view session check.
		return "", fmt.Errorf("crypto/rand: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// --- engine/WebView version floor -------------------------------------------

func parseVersionParts(v string) ([]int, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, errors.New("empty version")
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("invalid version %q", v)
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid version %q", v)
		}
		out = append(out, n)
	}
	return out, nil
}

func compareVersions(a, b []int) int {
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		var av, bv int
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

func checkMinimumWebViewVersion(sec Security) error {
	if sec.MinWebViewVersion == "" {
		return nil
	}
	min, err := parseVersionParts(sec.MinWebViewVersion)
	if err != nil {
		return fmt.Errorf("appkit: security: MinWebViewVersion: %w", err)
	}
	cur := platformWebViewVersion()
	if cur == "" {
		return nil
	}
	curParts, err := parseVersionParts(cur)
	if err != nil {
		return nil
	}
	if compareVersions(curParts, min) < 0 {
		return fmt.Errorf("appkit: WebView version %s is below the required minimum %s", cur, sec.MinWebViewVersion)
	}
	return nil
}

// buildCSPMetaScript returns a document-start script that inserts a CSP meta
// element. WebKitGTK cannot attach HTTP headers to custom-scheme responses, so
// the app:// origin receives its policy this way instead of as a header. Meta
// CSP enforces every directive except frame-ancestors, report-uri and sandbox.
func buildCSPMetaScript(csp string) string {
	return "(function(){try{var m=document.createElement('meta');" +
		"m.setAttribute('http-equiv','Content-Security-Policy');" +
		"m.setAttribute('content'," + jsonQuote(csp) + ");" +
		"var h=document.head||document.documentElement;if(h){h.appendChild(m);}}catch(e){}})();"
}

// viewCSP returns the effective CSP for a view during its construction (when
// the resolved security policy is set on the View).
func viewCSP(v *View) string {
	if v != nil && v.sec != nil {
		return v.sec.csp
	}
	return ""
}
