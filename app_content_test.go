package appkit

import (
	"strconv"
	"strings"
	"testing"
)

func TestRenderTemplateEdgeCases(t *testing.T) {
	if _, ok := renderTemplate(nil, "nil.html", []byte("<p>{{.URL}}</p>")); ok {
		t.Fatal("nil view must not render")
	}
	if _, ok := renderTemplate(&View{}, "bad.html", []byte("<p>{{.Broken")); ok {
		t.Fatal("parse error must report ok=false")
	}
	if _, ok := renderTemplate(&View{}, "exec.html", []byte("{{.NoSuchField}}")); ok {
		t.Fatal("execute error must report ok=false")
	}
	out, ok := renderTemplate(&View{URL: "app://app/index.html"}, "ok.html", []byte("<p>{{.URL}}</p>"))
	if !ok || !strings.Contains(string(out), "app://app/index.html") {
		t.Fatalf("valid render = %q ok=%v", string(out), ok)
	}
}

func TestParsedTemplateCacheReusesAndBounds(t *testing.T) {
	first := parsedTemplate("cache-reuse.html", []byte("<p>a</p>"))
	if first == nil {
		t.Fatal("parsedTemplate returned nil for a valid template")
	}
	if again := parsedTemplate("cache-reuse.html", []byte("<p>a</p>")); again != first {
		t.Fatal("identical source should reuse the cached template")
	}
	if changed := parsedTemplate("cache-reuse.html", []byte("<p>b</p>")); changed == first {
		t.Fatal("changed source should re-parse")
	}
	if bad := parsedTemplate("cache-bad.html", []byte("{{")); bad != nil {
		t.Fatal("invalid template should return nil")
	}
	for i := 0; i < templateCacheSize+8; i++ {
		parsedTemplate("cache-fill-"+strconv.Itoa(i)+".html", []byte("<p>x</p>"))
	}
	htmlTemplateCache.mu.Lock()
	n := len(htmlTemplateCache.entries)
	htmlTemplateCache.mu.Unlock()
	if n > templateCacheSize {
		t.Fatalf("template cache size = %d, want <= %d", n, templateCacheSize)
	}
	// After adding more than cap distinct pages, the cache must stay full (one
	// entry evicted at a time), not be wiped wholesale.
	if n != templateCacheSize {
		t.Fatalf("template cache size = %d, want %d (single-entry eviction)", n, templateCacheSize)
	}
}
