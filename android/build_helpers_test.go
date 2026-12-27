package android

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHostTagAndFileHelpers(t *testing.T) {
	tag := hostTag()
	want := "linux-x86_64"
	if runtime.GOOS == "darwin" {
		want = "darwin-x86_64"
	}
	if tag != want {
		t.Fatalf("hostTag() = %q, want %q", tag, want)
	}

	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !fileExists(file) {
		t.Fatal("fileExists(file) = false")
	}
	if fileExists(dir) {
		t.Fatal("fileExists(dir) = true, want false")
	}
	if fileExists(filepath.Join(dir, "missing")) {
		t.Fatal("fileExists(missing) = true")
	}
	if !dirExists(dir) {
		t.Fatal("dirExists(dir) = false")
	}
	if dirExists(file) {
		t.Fatal("dirExists(file) = true")
	}
	if !exists(file) || exists(dir) || exists(filepath.Join(dir, "missing")) {
		t.Fatal("exists() did not match expected file/dir semantics")
	}

	dst := filepath.Join(dir, "b.txt")
	if err := copyFile(file, dst); err != nil {
		t.Fatalf("copyFile: %v", err)
	}
	data, err := os.ReadFile(dst)
	if err != nil || string(data) != "hello" {
		t.Fatalf("copied content = %q err=%v", data, err)
	}
	if err := copyFile(filepath.Join(dir, "missing"), dst); err == nil {
		t.Fatal("copyFile with a missing source must error")
	}
}

func TestJavaMajorVersionParsing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fake java is not portable to Windows")
	}
	dir := t.TempDir()
	java := filepath.Join(dir, "java")
	if err := os.WriteFile(java,
		[]byte("#!/bin/sh\necho 'openjdk version \"21.0.3\" 2024-04-16' >&2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JAVA_HOME", "")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	major, detail := javaMajorVersion()
	if major != 21 {
		t.Fatalf("javaMajorVersion = %d (%q), want 21", major, detail)
	}

	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	homeJava := filepath.Join(home, "bin", "java")
	if err := os.WriteFile(homeJava,
		[]byte("#!/bin/sh\necho 'java version \"1.8.0_402\"' >&2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JAVA_HOME", home)
	if major, _ := javaMajorVersion(); major != 8 {
		t.Fatalf("JAVA_HOME javaMajorVersion = %d, want 8", major)
	}

	t.Setenv("JAVA_HOME", "")
	t.Setenv("PATH", t.TempDir())
	if major, detail := javaMajorVersion(); major != 0 || detail != "" {
		t.Fatalf("missing java = (%d,%q), want (0,\"\")", major, detail)
	}
}
