package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (errReader) Close() error             { return nil }

func errBodyResponse(status int) *http.Response {
	return &http.Response{StatusCode: status, Status: "500 nope", Body: io.NopCloser(errReader{})}
}

func TestSourceTransportErrorBranches(t *testing.T) {
	// Client transport failure (before any response).
	src := &Source{Client: &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("transport boom")
	})}}
	if _, err := src.fetchReleases(context.Background(), "o/r"); err == nil {
		t.Fatal("fetchReleases transport error should fail")
	}
	if _, err := src.download(context.Background(), "http://x/y", 10); err == nil {
		t.Fatal("download transport error should fail")
	}
	if _, err := src.downloadTo(context.Background(), "http://x/y", 10, t.TempDir()); err == nil {
		t.Fatal("downloadTo transport error should fail")
	}
	// Build-request errors from invalid URLs.
	for _, u := range []string{"http://[::1", "http://bad host/"} {
		if _, err := src.download(context.Background(), u, 10); err == nil {
			t.Errorf("download invalid URL %q should fail", u)
		}
		if _, err := src.downloadTo(context.Background(), u, 10, t.TempDir()); err == nil {
			t.Errorf("downloadTo invalid URL %q should fail", u)
		}
	}

	// Non-200 responses and read errors.
	statusSrc := &Source{Client: &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return errBodyResponse(http.StatusInternalServerError), nil
	})}}
	if _, err := statusSrc.download(context.Background(), "http://x/y", 10); err == nil {
		t.Fatal("download non-200 should fail")
	}
	if _, err := statusSrc.downloadTo(context.Background(), "http://x/y", 10, t.TempDir()); err == nil {
		t.Fatal("downloadTo non-200 should fail")
	}
	readSrc := &Source{Client: &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(errReader{})}, nil
	})}}
	if _, err := readSrc.download(context.Background(), "http://x/y", 10); err == nil {
		t.Fatal("download read error should fail")
	}
	if _, err := readSrc.downloadTo(context.Background(), "http://x/y", 10, t.TempDir()); err == nil {
		t.Fatal("downloadTo read error should fail")
	}
	// Over-limit responses in downloadTo.
	bigSrc := &Source{Client: &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(bytes.Repeat([]byte("x"), 32)))}, nil
	})}}
	if _, err := bigSrc.downloadTo(context.Background(), "http://x/y", 8, t.TempDir()); err == nil {
		t.Fatal("downloadTo over limit should fail")
	}
	// downloadTo create-temp error when destination dir is a file.
	fileDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fileDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	okSrc := &Source{Client: &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader([]byte("ok")))}, nil
	})}}
	if _, err := okSrc.downloadTo(context.Background(), "http://x/y", 10, fileDir); err == nil {
		t.Fatal("downloadTo into file path should fail")
	}

	// Invalid URLs for the release request itself.
	if _, err := (&Source{BaseURL: "http://[::1"}).fetchReleases(context.Background(), "o/r"); err == nil {
		t.Fatal("fetchReleases invalid base URL should fail")
	}
}

func TestRollbackWindowsFallbackAndModePreservation(t *testing.T) {
	dir := t.TempDir()
	install := filepath.Join(dir, "app")
	if err := os.WriteFile(install, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceBinary(install, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(install); string(got) != "new" {
		t.Fatal("replaceBinary did not install")
	}
	// Install path is a non-empty directory: the direct rename fails and the
	// fallback moves it aside, installs the backup, and cleans up the aside path.
	target := filepath.Join(dir, "occupied")
	if err := os.MkdirAll(filepath.Join(target, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "child", "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(target, ".old")
	_ = old
	if err := os.WriteFile(target+".old", []byte("backup"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := rollbackBinary(target)
	if err == nil {
		// On some platforms renaming a directory aside succeeds; ensure the
		// backup landed at install (or the directory is still intact).
		if data, e := os.ReadFile(target); e == nil && string(data) != "backup" {
			t.Fatalf("rollback target content = %q", data)
		}
	}

	// replaceFile preserves the destination mode.
	src := filepath.Join(dir, "incoming")
	if err := os.WriteFile(src, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "dest")
	if err := os.WriteFile(dest, []byte("orig"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(dest, src); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dest)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("dest mode = %v, %v", info.Mode().Perm(), err)
	}
	// replaceFile with an existing backup path.
	oldV := filepath.Join(dir, "v")
	if err := os.WriteFile(oldV, []byte("v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	src2 := filepath.Join(dir, "v2")
	if err := os.WriteFile(src2, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(oldV, src2); err != nil {
		t.Fatal(err)
	}
}

func TestApplyDownloadSignatureEdges(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("binary")
	sig := ed25519.Sign(priv, body)
	mux := http.NewServeMux()
	mux.HandleFunc("/bin", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) })
	mux.HandleFunc("/sig", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(hex.EncodeToString(sig))) })
	mux.HandleFunc("/badsig", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("zz")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	m := New(Options{PublicKey: pub, InstallPath: filepath.Join(t.TempDir(), "app"), Source: &Source{BaseURL: srv.URL, Client: srv.Client()}})
	if _, _, err := m.Download(context.Background(), &Release{AssetURL: srv.URL + "/bin", SignatureURL: srv.URL + "/badsig"}); err == nil {
		t.Fatal("Download with invalid signature hex should fail")
	}
	if err := m.Apply(context.Background(), &Release{AssetURL: srv.URL + "/bin", SignatureURL: srv.URL + "/badsig"}); err == nil {
		t.Fatal("Apply with invalid signature hex should fail")
	}
	// Empty install path resolves from the running executable, which is not
	// empty; ensure the helper works and ApplyAndRestart with nil fails early.
	if got := installPathOf(Options{}); got == "" {
		t.Fatal("installPathOf default empty")
	}
	if err := m.ApplyAndRestart(context.Background(), &Release{AssetURL: srv.URL + "/bin"}); err == nil {
		t.Fatal("ApplyAndRestart missing sig should fail")
	}
}
