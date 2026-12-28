package appkit

import (
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"strings"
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
}

type contentResponse struct {
	Body []byte
	MIME string
}

type contentFunc func(*contentRequest) *contentResponse

// fsContentFunc serves App.FS under the app:// origin. Asset bytes are read
// verbatim from the FS on each request - pages are not templated server-side.
// Expose dynamic data to a page through a binding (for example a custom
// function in View.Bind) instead of server-side rendering.
func fsContentFunc(root fs.FS) contentFunc {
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
		return &contentResponse{Body: data, MIME: contentTypeByName(name)}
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
	srv, _, err := startLocalServerWithCSP(fsContentFunc(s.cfg.FS), viewCSP(v))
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
