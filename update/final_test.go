package update

import (
	"context"
	"crypto/ed25519"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestFinalUpdateBranches(t *testing.T) {
	if err := VerifyBytes(make([]byte, ed25519.PublicKeySize), []byte("x"), []byte("short")); err == nil || !strings.Contains(err.Error(), "invalid signature length") {
		t.Fatalf("VerifyBytes short signature = %v", err)
	}
	m := New(Options{Repo: "o/r", Current: "1.0.0"})
	if _, _, err := m.Download(context.Background(), &Release{AssetURL: "http://x/bin"}); err == nil {
		t.Fatal("Download without signature URL should fail")
	}
	failSrc := &Source{Client: &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return nil, io.ErrUnexpectedEOF
	})}}
	mFail := New(Options{Repo: "o/r", Source: failSrc})
	if _, _, err := mFail.Download(context.Background(), &Release{AssetURL: "http://x/bin", SignatureURL: "http://x/sig"}); err == nil {
		t.Fatal("Download with failing transport should fail")
	}
	body := `[
	  {"draft": true, "tag_name": "v9.9.9", "assets": []},
	  {"draft": false, "tag_name": "not-semver", "assets": []},
	  {"draft": false, "tag_name": "v9.0.0", "assets": [{"name": "other"}]}
	]`
	src := &Source{Client: &http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	if rel, err := New(Options{Repo: "o/r", Current: "", Source: src}).Check(context.Background()); err != nil || rel != nil {
		t.Fatalf("Check current empty = %v, %v", rel, err)
	}
}
