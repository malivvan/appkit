package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSourceHelpersAndHTTPErrorPaths(t *testing.T) {
	s := &Source{BaseURL: " http://example.test/ ", UserAgent: "ua"}
	if got := s.apiBase(); got != "http://example.test" {
		t.Fatalf("apiBase = %q", got)
	}
	if got := s.userAgent(); got != "ua" {
		t.Fatalf("userAgent = %q", got)
	}
	if c := s.httpClient(); c == nil {
		t.Fatal("httpClient returned nil")
	}
	t.Setenv("GITHUB_TOKEN", "envtok")
	if got := (&Source{}).token(); got != "envtok" {
		t.Fatalf("token env = %q", got)
	}
	if got := (&Source{Token: "explicit"}).token(); got != "explicit" {
		t.Fatalf("token explicit = %q", got)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases":
			if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("User-Agent") != "ua" {
				http.Error(w, "bad headers", http.StatusUnauthorized)
				return
			}
			if r.URL.Query().Get("per_page") != "30" {
				http.Error(w, "bad query", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode([]githubRelease{{TagName: "v1.0.0"}})
		case "/status":
			http.Error(w, "nope", http.StatusNotFound)
		case "/badjson":
			_, _ = w.Write([]byte("{"))
		case "/body":
			_, _ = w.Write([]byte("abcdef"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	src := &Source{BaseURL: srv.URL, Token: "tok", UserAgent: "ua", Client: srv.Client()}
	rels, err := src.fetchReleases(context.Background(), "o/r")
	if err != nil || len(rels) != 1 || rels[0].TagName != "v1.0.0" {
		t.Fatalf("fetchReleases = %+v, %v", rels, err)
	}
	if _, err := src.fetchReleases(context.Background(), "bad/repo"); err == nil {
		t.Fatal("non-200 releases response should fail")
	}
	badJSON := &Source{BaseURL: srv.URL + "/badjson/../../", Client: srv.Client()}
	_ = badJSON
	if _, err := (&Source{BaseURL: "http://[::1", Client: srv.Client()}).fetchReleases(context.Background(), "o/r"); err == nil {
		t.Fatal("invalid base URL should fail request construction")
	}

	data, err := src.download(context.Background(), srv.URL+"/body", 6)
	if err != nil || string(data) != "abcdef" {
		t.Fatalf("download = %q, %v", data, err)
	}
	if _, err := src.download(context.Background(), srv.URL+"/body", 3); err == nil {
		t.Fatal("download over limit should fail")
	}
	if _, err := src.download(context.Background(), srv.URL+"/status", 10); err == nil {
		t.Fatal("download non-200 should fail")
	}
	if _, err := src.download(context.Background(), "http://[::1", 10); err == nil {
		t.Fatal("download invalid URL should fail")
	}

	dir := t.TempDir()
	tmp, err := src.downloadTo(context.Background(), srv.URL+"/body", 10, dir)
	if err != nil {
		t.Fatalf("downloadTo: %v", err)
	}
	if got, _ := os.ReadFile(tmp); string(got) != "abcdef" {
		t.Fatalf("downloaded temp file = %q", got)
	}
	if _, err := src.downloadTo(context.Background(), srv.URL+"/body", 2, dir); err == nil {
		t.Fatal("downloadTo over limit should fail")
	}
	if _, err := src.downloadTo(context.Background(), srv.URL+"/status", 10, dir); err == nil {
		t.Fatal("downloadTo non-200 should fail")
	}
	if _, err := src.downloadTo(context.Background(), srv.URL+"/body", 10, filepath.Join(dir, "missing")); err == nil {
		t.Fatal("downloadTo missing directory should fail")
	}
	if _, err := src.downloadTo(context.Background(), "http://[::1", 10, dir); err == nil {
		t.Fatal("downloadTo invalid URL should fail")
	}

	// Parse failure for a valid server returning malformed JSON.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{"))
	}))
	defer bad.Close()
	if _, err := (&Source{BaseURL: bad.URL, Client: bad.Client()}).fetchReleases(context.Background(), "o/r"); err == nil {
		t.Fatal("malformed releases JSON should fail")
	}
}

func TestApplyAndRollbackErrorBranches(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("new binary")
	sig := ed25519.Sign(priv, body)

	// Server with configurable binary/signature responses.
	mux := http.NewServeMux()
	var binStatus, sigStatus int
	var sigBody string
	mux.HandleFunc("/bin", func(w http.ResponseWriter, r *http.Request) {
		if binStatus != 0 {
			w.WriteHeader(binStatus)
			return
		}
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/sig", func(w http.ResponseWriter, r *http.Request) {
		if sigStatus != 0 {
			w.WriteHeader(sigStatus)
			return
		}
		if sigBody != "" {
			_, _ = w.Write([]byte(sigBody))
			return
		}
		_, _ = w.Write([]byte(hex.EncodeToString(sig)))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	install := filepath.Join(dir, "app")
	if err := os.WriteFile(install, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(Options{
		PublicKey: pub, InstallPath: install,
		Source: &Source{BaseURL: srv.URL, Client: srv.Client()},
	})
	rel := &Release{
		AssetURL:     srv.URL + "/bin",
		SignatureURL: srv.URL + "/sig",
	}

	if err := m.Apply(context.Background(), &Release{AssetURL: srv.URL + "/bin"}); err == nil {
		t.Fatal("Apply without signature URL should fail")
	}
	if err := m.Apply(context.Background(), &Release{SignatureURL: srv.URL + "/sig"}); err == nil {
		t.Fatal("Apply without asset URL should fail")
	}
	binStatus = http.StatusInternalServerError
	if err := m.Apply(context.Background(), rel); err == nil {
		t.Fatal("Apply with download failure should fail")
	}
	binStatus = 0
	sigStatus = http.StatusInternalServerError
	if err := m.Apply(context.Background(), rel); err == nil {
		t.Fatal("Apply with signature download failure should fail")
	}
	sigStatus = 0
	sigBody = "zz"
	if err := m.Apply(context.Background(), rel); err == nil {
		t.Fatal("Apply with invalid signature hex should fail")
	}
	sigBody = hex.EncodeToString(ed25519.Sign(priv, []byte("other")))
	if err := m.Apply(context.Background(), rel); err == nil {
		t.Fatal("Apply with wrong signature should fail")
	}
	sigBody = ""
	// Successful Apply into a fresh install path.
	fresh := filepath.Join(dir, "fresh-app")
	m2 := New(Options{
		PublicKey: pub, InstallPath: fresh,
		Source: &Source{BaseURL: srv.URL, Client: srv.Client()},
	})
	if err := m2.Apply(context.Background(), rel); err != nil {
		t.Fatalf("Apply fresh: %v", err)
	}
	if got, _ := os.ReadFile(fresh); string(got) != string(body) {
		t.Fatalf("fresh install = %q", got)
	}

	// Download/Verify package helpers.
	if _, _, err := m.Download(context.Background(), &Release{AssetURL: srv.URL + "/bin", SignatureURL: srv.URL + "/status"}); err == nil {
		t.Fatal("Download with failing signature should fail")
	}
	if err := Verify(Options{PublicKey: pub}, body, sig); err != nil {
		t.Fatalf("Verify package helper: %v", err)
	}

	// ApplyAndRestart with a shell-script "binary" that records its launch.
	marker := filepath.Join(dir, "restarted")
	script := []byte("#!/bin/sh\ntouch " + marker + "\n")
	sig2 := ed25519.Sign(priv, script)
	body = script
	sig = sig2
	mux2 := http.NewServeMux()
	mux2.HandleFunc("/bin", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(script) })
	mux2.HandleFunc("/sig", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hex.EncodeToString(sig2)))
	})
	srv2 := httptest.NewServer(mux2)
	defer srv2.Close()
	target := filepath.Join(dir, "restart-target")
	m3 := New(Options{
		PublicKey: pub, InstallPath: target,
		Source: &Source{BaseURL: srv2.URL, Client: srv2.Client()},
	})
	if err := m3.ApplyAndRestart(context.Background(), &Release{
		AssetURL: srv2.URL + "/bin", SignatureURL: srv2.URL + "/sig",
	}); err != nil {
		t.Fatalf("ApplyAndRestart: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("restarted script did not run: %v", err)
	}

	// replaceBinary/replaceFile error branches.
	if err := replaceBinary(filepath.Join(dir, "missing-dir", "x"), []byte("x")); err == nil {
		t.Fatal("replaceBinary in missing dir should fail")
	}
	if err := replaceFile(filepath.Join(dir, "target"), filepath.Join(dir, "missing-src")); err == nil {
		t.Fatal("replaceFile with missing source should fail")
	}
	if err := rollbackBinary(filepath.Join(dir, "no-backup")); err == nil {
		t.Fatal("rollbackBinary without backup should fail")
	}
	if !strings.HasPrefix(assetName(Options{Name: "x"}, "1.0.0"), "x_") {
		t.Fatal("assetName default prefix mismatch")
	}
}

func TestSemVerIsNewerAndDecodeEdges(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"2.0.0", "1.9.9", true},
		{"1.0.0", "2.0.0", false},
		{"1.0.0", "1.0.0", false},
		{"1.0.0-beta.1", "1.0.0", false},
		{"1.0.0", "1.0.0-beta.1", true},
	} {
		got, err := IsNewer(tc.a, tc.b)
		if err != nil {
			t.Fatalf("IsNewer(%s, %s): %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Errorf("IsNewer(%s, %s) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
	if _, err := IsNewer("bad", "1.0.0"); err == nil {
		t.Fatal("IsNewer invalid candidate should fail")
	}
	if _, err := IsNewer("1.0.0", "bad"); err == nil {
		t.Fatal("IsNewer invalid current should fail")
	}
	if _, err := ParseSemVer(""); err == nil {
		t.Fatal("empty semver should fail")
	}
	if v, err := ParseSemVer("1.2"); err != nil || v.String() != "1.2.0" {
		t.Fatalf("ParseSemVer(1.2) = %q, %v", v.String(), err)
	}
	if _, err := ParseSemVer("1."); err == nil {
		t.Fatal("empty semver part should fail")
	}
	if _, err := ParseSemVer("1.2.3.4"); err == nil {
		t.Fatal("too many semver parts should fail")
	}
	if _, err := ParseSemVer("x.1.2"); err == nil {
		t.Fatal("non-numeric semver should fail")
	}
}
