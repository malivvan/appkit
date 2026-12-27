package appkit

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"sync"
)

// schemeName is the custom URL scheme App.FS content is served under. Virtual
// (non-http) origins are treated as secure contexts, so the page gets
// crypto.subtle, getUserMedia and SharedArrayBuffer without a TLS certificate.
const schemeName = "app"

// Cross-origin isolation headers sent with every app:// response. They keep the
// origin "cross-origin isolated", which SharedArrayBuffer requires.
const (
	headerCOOP = "Cross-Origin-Opener-Policy"
	headerCOEP = "Cross-Origin-Embedder-Policy"
	headerCORP = "Cross-Origin-Resource-Policy"
	headerCSP  = "Content-Security-Policy"

	valSameOrigin  = "same-origin"
	valRequireCorp = "require-corp"
)

type contentRequest struct {
	Method string
	URL    string
	View   *View
}

type contentResponse struct {
	Body []byte
	MIME string
}

type contentFunc func(*contentRequest) *contentResponse

// fsContentFunc serves App.FS under the app:// origin. Asset bytes are read from
// the FS on each request; parsed HTML templates are cached separately (see
// parsedTemplate). That keeps dynamic FS implementations correct at the cost of
// re-reading static assets on reload — acceptable because embed.FS reads are
// cheap and the engine caches responses per page load.
func fsContentFunc(root fs.FS, view *View) contentFunc {
	if root == nil {
		return nil
	}
	return func(r *contentRequest) *contentResponse {
		u, err := url.Parse(r.URL)
		if err != nil {
			return nil
		}
		name, ok := cleanContentPath(u.Path)
		if !ok {
			return nil
		}
		data, err := fs.ReadFile(root, name)
		if err != nil {
			return nil
		}
		if r.View == nil {
			r.View = view
		}
		if isHTMLFile(name) {
			if rendered, ok := renderTemplate(view, name, data); ok {
				data = rendered
			}
		}
		return &contentResponse{Body: data, MIME: contentTypeByName(name)}
	}
}

func isHTMLFile(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		return true
	default:
		return false
	}
}

// cleanContentPath normalizes a request path and rejects anything that is not a
// valid fs.FS path (in particular traversal attempts). It collapses "." and ".."
// segments and clamps at the content root, then verifies the result with
// fs.ValidPath so a custom FS never receives a malformed or escaping name.
func cleanContentPath(urlPath string) (string, bool) {
	clean := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if clean == "" || clean == "." {
		return "index.html", true
	}
	if strings.ContainsRune(clean, 0) || !fs.ValidPath(clean) {
		return "", false
	}
	return clean, true
}

func contentTypeByName(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".ico":
		return "image/x-icon"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".wasm":
		return "application/wasm"
	default:
		return "application/octet-stream"
	}
}

func resolveAppURL(base, raw string) string {
	if base == "" || !strings.HasPrefix(raw, schemeName+"://") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	out := base + u.Path
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		out += "#" + u.EscapedFragment()
	}
	return out
}

// templateCacheSize bounds the parsed-template cache. App.FS carries a handful
// of HTML pages, so the cap only guards against a pathological dynamic FS.
const templateCacheSize = 256

type templateCacheEntry struct {
	src  []byte
	tmpl *template.Template
}

var htmlTemplateCache = struct {
	mu      sync.Mutex
	entries map[string]templateCacheEntry
}{entries: make(map[string]templateCacheEntry)}

// parsedTemplate returns a cached parsed template for name, re-parsing only
// when the source bytes differ from the cached copy. Parsing HTML templates on
// every page load (including reloads and multi-view apps) is pure waste when
// App.FS serves the same bytes; comparing the source keeps the cache correct
// for dynamic filesystems too. Parsed html/template values are safe for
// concurrent Execute.
func parsedTemplate(name string, data []byte) *template.Template {
	cache := &htmlTemplateCache
	cache.mu.Lock()
	if e, ok := cache.entries[name]; ok && bytes.Equal(e.src, data) {
		cache.mu.Unlock()
		return e.tmpl
	}
	cache.mu.Unlock()

	tmpl, err := template.New(name).Parse(string(data))
	if err != nil {
		return nil
	}
	src := append([]byte(nil), data...)
	cache.mu.Lock()
	if _, exists := cache.entries[name]; !exists && len(cache.entries) >= templateCacheSize {
		// Evict a single arbitrary entry instead of clearing the whole cache.
		for k := range cache.entries {
			delete(cache.entries, k)
			break
		}
	}
	cache.entries[name] = templateCacheEntry{src: src, tmpl: tmpl}
	cache.mu.Unlock()
	return tmpl
}

// renderTemplate executes an HTML page from App.FS as a template with the
// requesting View as its data. It uses html/template (never text/template) so
// contextual auto-escaping applies to every action: a page can never emit
// markup out of View data that was not meant as markup. A parse or execute
// failure reports ok=false, and the caller serves the original bytes verbatim.
func renderTemplate(view *View, name string, data []byte) (rendered []byte, ok bool) {
	if view == nil {
		return nil, false
	}
	tmpl := parsedTemplate(name, data)
	if tmpl == nil {
		return nil, false
	}
	var buf bytes.Buffer
	buf.Grow(len(data) + 64)
	if err := tmpl.Execute(&buf, view); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

func invokeContentFunc(serve contentFunc, req *contentRequest) (resp *contentResponse) {
	defer func() {
		if recover() != nil {
			resp = nil
		}
	}()
	return serve(req)
}

func contentMIME(r *contentResponse) string {
	if r.MIME != "" {
		return r.MIME
	}
	return "application/octet-stream"
}

func contentRootFor(v *View, forceLoopback bool) (base string, transient *localServer, err error) {
	s := activeRuntime.Load()
	if s == nil || s.cfg.FS == nil {
		return "", nil, nil
	}
	if !s.cfg.HTTP && !forceLoopback {
		return "", nil, nil
	}
	srv, err := s.startContentServer(v)
	if err != nil {
		return "", nil, err
	}
	if srv == nil {
		return "", nil, nil
	}
	return srv.base, srv, nil
}

func (s *appRuntime) startContentServer(v *View) (*localServer, error) {
	if s.cfg.FS == nil {
		return nil, nil
	}
	srv, _, err := startLocalServerWithCSP(fsContentFunc(s.cfg.FS, v), viewCSP(v))
	if err != nil {
		return nil, fmt.Errorf("appkit: serve App.FS for a view: %w", err)
	}
	return srv, nil
}

func closeLoopbackServer(srv *localServer) {
	if srv == nil {
		return
	}
	_ = srv.Close()
}
