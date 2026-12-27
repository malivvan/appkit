//go:build (linux || freebsd || netbsd) && !android

package appkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstanceUnixHelpers(t *testing.T) {
	dir := t.TempDir()
	if !isDirWritable(dir) {
		t.Fatal("temp dir should be writable")
	}
	if isDirWritable(filepath.Join(dir, "missing")) {
		t.Fatal("missing dir should not be writable")
	}

	// privateFallbackDir uses a private temp dir directly, otherwise creates a
	// per-user 0700 subdirectory.
	priv := filepath.Join(dir, "private")
	if err := os.MkdirAll(priv, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", priv)
	if got := privateFallbackDir(); got != priv {
		t.Fatalf("privateFallbackDir private tmp = %q, want %q", got, priv)
	}
	shared := filepath.Join(dir, "shared")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", shared)
	got := privateFallbackDir()
	if !strings.HasPrefix(got, shared) || filepath.Base(got) == filepath.Base(shared) {
		t.Fatalf("privateFallbackDir shared tmp = %q", got)
	}
	info, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("fallback dir mode = %o, want private", info.Mode().Perm())
	}
	if !ownedByCurrentUser(info) {
		t.Fatal("fallback dir should be owned by current user")
	}
}

func TestUnixOpenAndGPUProfileHelpers(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "xdg-open"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	if err := openURL("https://example.com"); err == nil {
		t.Fatal("failing xdg-open should surface an error")
	}

	// refreshDesktopCaches runs the first available kbuildsycoca tool.
	marker := filepath.Join(bin, "ran")
	if err := os.WriteFile(filepath.Join(bin, "kbuildsycoca6"), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	refreshDesktopCaches()

	for _, profile := range []string{"", "auto", "nvidia", "amd", "intel", "none", "bogus"} {
		env := map[string]string{"APPKIT_GPU_PROFILE": profile}
		configureGPUEnv(func(k string) string { return env[k] }, func(k, v string) error {
			env[k] = v
			return nil
		}, func(gpu string) bool { return gpu == "nvidia" })
	}
}
