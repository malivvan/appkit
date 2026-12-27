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
	"testing"
)

func TestCheckDownloadApplyRollback(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	newBinary := []byte("NEW BINARY v1.2.3")
	sig := ed25519.Sign(priv, newBinary)

	asset := assetName(Options{Name: "myapp"}, "1.2.3")

	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/repos/owner/repo/releases", func(w http.ResponseWriter, r *http.Request) {
		rels := []githubRelease{
			{
				TagName:    "v1.3.0-beta.1",
				Prerelease: true,
				Assets: []githubAsset{
					{Name: asset, BrowserDownloadURL: srv.URL + "/assets/bin"},
					{Name: asset + ".sig", BrowserDownloadURL: srv.URL + "/assets/sig"},
				},
			},
			{
				TagName: "v1.2.3",
				Assets: []githubAsset{
					{Name: asset, BrowserDownloadURL: srv.URL + "/assets/bin"},
					{Name: asset + ".sig", BrowserDownloadURL: srv.URL + "/assets/sig"},
				},
			},
			{
				TagName: "v1.0.0",
				Assets: []githubAsset{
					{Name: asset, BrowserDownloadURL: srv.URL + "/assets/bin"},
					{Name: asset + ".sig", BrowserDownloadURL: srv.URL + "/assets/sig"},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(rels)
	})
	mux.HandleFunc("/assets/bin", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(newBinary)
	})
	mux.HandleFunc("/assets/sig", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hex.EncodeToString(sig) + "\n"))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	install := filepath.Join(t.TempDir(), "myapp")
	if err := os.WriteFile(install, []byte("OLD BINARY"), 0o755); err != nil {
		t.Fatal(err)
	}

	opts := Options{
		PublicKey:   pub,
		Repo:        "owner/repo",
		Current:     "1.0.0",
		Name:        "myapp",
		InstallPath: install,
		Source:      &Source{BaseURL: srv.URL, Client: srv.Client()},
	}
	ctx := context.Background()
	m := New(opts)

	// Stable channel must skip the newer prerelease and pick 1.2.3.
	rel, err := m.Check(ctx)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if rel == nil || rel.Version != "1.2.3" {
		t.Fatalf("check = %+v, want 1.2.3", rel)
	}

	// Beta channel picks the prerelease.
	beta := New(Options{
		PublicKey: pub, Repo: "owner/repo", Current: "1.0.0", Name: "myapp",
		InstallPath: install, Channel: "beta",
		Source: &Source{BaseURL: srv.URL, Client: srv.Client()},
	})
	relBeta, err := beta.Check(ctx)
	if err != nil {
		t.Fatalf("beta check: %v", err)
	}
	if relBeta == nil || relBeta.Version != "1.3.0-beta.1" {
		t.Fatalf("beta check = %+v, want 1.3.0-beta.1", relBeta)
	}

	// Up-to-date returns nil.
	upToDate := New(Options{
		PublicKey: pub, Repo: "owner/repo", Current: "2.0.0", Name: "myapp",
		InstallPath: install, Source: &Source{BaseURL: srv.URL, Client: srv.Client()},
	})
	if rel, err := upToDate.Check(ctx); err != nil || rel != nil {
		t.Fatalf("up-to-date check = %+v, %v; want nil, nil", rel, err)
	}

	// Download + verify.
	binary, sigBytes, err := m.Download(ctx, rel)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if string(binary) != string(newBinary) {
		t.Fatal("downloaded binary mismatch")
	}
	if err := m.Verify(binary, sigBytes); err != nil {
		t.Fatalf("verify: %v", err)
	}

	// Apply replaces the install and keeps the backup.
	if err := m.Apply(ctx, rel); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, _ := os.ReadFile(install)
	if string(got) != string(newBinary) {
		t.Fatalf("install after apply = %q", got)
	}
	if _, err := os.Stat(install + ".old"); err != nil {
		t.Fatalf("backup after apply: %v", err)
	}

	// Rollback restores the original.
	if err := m.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	got, _ = os.ReadFile(install)
	if string(got) != "OLD BINARY" {
		t.Fatalf("install after rollback = %q", got)
	}
}

func TestCheckRejectsTamperedSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	newBinary := []byte("real binary")
	sig := ed25519.Sign(priv, newBinary)
	asset := assetName(Options{Name: "myapp"}, "1.1.0")

	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/repos/owner/repo/releases", func(w http.ResponseWriter, r *http.Request) {
		rels := []githubRelease{{
			TagName: "v1.1.0",
			Assets: []githubAsset{
				{Name: asset, BrowserDownloadURL: srv.URL + "/bin"},
				{Name: asset + ".sig", BrowserDownloadURL: srv.URL + "/sig"},
			},
		}}
		_ = json.NewEncoder(w).Encode(rels)
	})
	mux.HandleFunc("/bin", func(w http.ResponseWriter, r *http.Request) {
		// Serve different bytes than were signed.
		_, _ = w.Write([]byte("MALICIOUS binary"))
	})
	mux.HandleFunc("/sig", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hex.EncodeToString(sig)))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	m := New(Options{
		PublicKey: pub, Repo: "owner/repo", Current: "1.0.0", Name: "myapp",
		Source: &Source{BaseURL: srv.URL, Client: srv.Client()},
	})
	rel, err := m.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	binary, sigBytes, err := m.Download(context.Background(), rel)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(binary, sigBytes); err == nil {
		t.Fatal("expected verification failure for tampered binary")
	}
}

func TestDownloadToEnforcesLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789abcdefghij"))
	}))
	defer srv.Close()
	s := &Source{BaseURL: srv.URL, Client: srv.Client()}
	dir := t.TempDir()

	if path, err := s.downloadTo(context.Background(), srv.URL+"/big", 10, dir); err == nil {
		_ = os.Remove(path)
		t.Fatal("expected oversize error")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("temp file left behind after oversize: %v", entries)
	}
	path, err := s.downloadTo(context.Background(), srv.URL+"/big", 64, dir)
	if err != nil {
		t.Fatalf("downloadTo within limit: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "0123456789abcdefghij" {
		t.Fatalf("downloaded %q, %v", got, err)
	}
}

func TestCheckVersionTokenMatchesTagSpelling(t *testing.T) {
	opts := Options{
		Name:         "myapp",
		AssetPattern: "{name}_{version}",
		Repo:         "owner/repo",
		Current:      "1.0.0",
	}
	asset := assetName(opts, "v1.2.3") // myapp_v1.2.3 (tag spelling)

	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/repos/owner/repo/releases", func(w http.ResponseWriter, r *http.Request) {
		rels := []githubRelease{{
			TagName: "v1.2.3",
			Assets: []githubAsset{
				{Name: asset, BrowserDownloadURL: srv.URL + "/bin"},
				{Name: asset + ".sig", BrowserDownloadURL: srv.URL + "/sig"},
			},
		}}
		_ = json.NewEncoder(w).Encode(rels)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()
	opts.Source = &Source{BaseURL: srv.URL, Client: srv.Client()}

	rel, err := New(opts).Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel == nil || rel.Version != "1.2.3" {
		t.Fatalf("Check = %+v, want version 1.2.3", rel)
	}
}
