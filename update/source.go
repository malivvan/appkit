package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	defaultGitHubAPI = "https://api.github.com"
	defaultUserAgent = "appkit-update"
	maxAssetBytes    = 1 << 30 // 1 GiB binary cap
)

// Source configures the GitHub Releases HTTP transport. The zero value talks to
// the public GitHub API with a 30s-timeout client. Set BaseURL/Client for tests
// or GitHub Enterprise, and Token (or GITHUB_TOKEN) for private repos and rate
// limits. Downloaded assets are capped at 1 GiB (maxAssetBytes) and streamed to
// a temp file by downloadTo.
type Source struct {
	BaseURL   string
	Token     string
	Client    *http.Client
	UserAgent string
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubRelease struct {
	TagName    string        `json:"tag_name"`
	Name       string        `json:"name"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	Assets     []githubAsset `json:"assets"`
}

func (s *Source) apiBase() string {
	base := strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	if base == "" {
		base = defaultGitHubAPI
	}
	return base
}

func (s *Source) httpClient() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (s *Source) userAgent() string {
	if strings.TrimSpace(s.UserAgent) != "" {
		return s.UserAgent
	}
	return defaultUserAgent
}

func (s *Source) token() string {
	if s.Token != "" {
		return s.Token
	}
	return os.Getenv("GITHUB_TOKEN")
}

// fetchReleases lists the repository's releases (newest first, up to 30).
func (s *Source) fetchReleases(ctx context.Context, repo string) ([]githubRelease, error) {
	url := s.apiBase() + "/repos/" + repo + "/releases?per_page=30"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("update: build request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", s.userAgent())
	if tok := s.token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("update: fetch releases: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("update: fetch releases: %s", resp.Status)
	}
	var rels []githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rels); err != nil {
		return nil, fmt.Errorf("update: decode releases: %w", err)
	}
	return rels, nil
}

// download fetches url into memory, enforcing a size limit.
func (s *Source) download(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("update: build download request: %w", err)
	}
	req.Header.Set("User-Agent", s.userAgent())
	if tok := s.token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("update: download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("update: download: %s", resp.Status)
	}
	if limit <= 0 {
		limit = maxAssetBytes
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("update: read download: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("update: download exceeds %d bytes", limit)
	}
	return data, nil
}

// downloadTo streams url into a temp file in dir, enforcing limit bytes, and
// returns the temp file path. The file is removed on error. Unlike download it
// does not buffer the whole asset in memory.
func (s *Source) downloadTo(ctx context.Context, url string, limit int64, dir string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("update: build download request: %w", err)
	}
	req.Header.Set("User-Agent", s.userAgent())
	if tok := s.token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("update: download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("update: download: %s", resp.Status)
	}
	if limit <= 0 {
		limit = maxAssetBytes
	}
	f, err := os.CreateTemp(dir, ".appkit-update-*")
	if err != nil {
		return "", fmt.Errorf("update: create temp file: %w", err)
	}
	name := f.Name()
	cleanup := func() { _ = f.Close(); _ = os.Remove(name) }
	n, err := io.Copy(f, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		cleanup()
		return "", fmt.Errorf("update: read download: %w", err)
	}
	if n > limit {
		cleanup()
		return "", fmt.Errorf("update: download exceeds %d bytes", limit)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", fmt.Errorf("update: close temp file: %w", err)
	}
	return name, nil
}
