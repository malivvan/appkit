package android

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFindSDKNDKAndJavaBranches(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))
	t.Setenv("ANDROID_NDK_HOME", "")

	sdk1 := filepath.Join(home, "sdk-env")
	if err := os.MkdirAll(sdk1, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", sdk1)
	t.Setenv("ANDROID_SDK_ROOT", "")
	if got, err := FindSDK(); err != nil || got != sdk1 {
		t.Fatalf("FindSDK ANDROID_HOME = %q, %v", got, err)
	}
	sdk2 := filepath.Join(home, "sdk-root")
	if err := os.MkdirAll(sdk2, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", filepath.Join(home, "missing"))
	t.Setenv("ANDROID_SDK_ROOT", sdk2)
	if got, err := FindSDK(); err != nil || got != sdk2 {
		t.Fatalf("FindSDK SDK_ROOT = %q, %v", got, err)
	}
	// Managed home.
	managed := filepath.Join(home, ".appkit", "sdk")
	if err := os.MkdirAll(managed, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	if got, err := FindSDK(); err != nil || got != managed {
		t.Fatalf("FindSDK managed = %q, %v", got, err)
	}
	// Home default candidate.
	t.Setenv("APPKIT_HOME", filepath.Join(home, "empty-appkit"))
	fallback := filepath.Join(home, "Android", "Sdk")
	if runtime.GOOS == "darwin" {
		fallback = filepath.Join(home, "Library", "Android", "sdk")
	}
	if err := os.MkdirAll(fallback, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := FindSDK(); err != nil || got != fallback {
		t.Fatalf("FindSDK home fallback = %q, %v", got, err)
	}
	if err := os.RemoveAll(fallback); err != nil {
		t.Fatal(err)
	}
	if _, err := FindSDK(); err == nil {
		t.Fatal("FindSDK with no candidates should fail")
	}

	// NDK: env override, newest under SDK, empty ndk dir, and missing SDK.
	ndkDir := filepath.Join(home, "ndk-env")
	if err := os.MkdirAll(ndkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_NDK_HOME", ndkDir)
	if got, err := FindNDK(); err != nil || got != ndkDir {
		t.Fatalf("FindNDK env = %q, %v", got, err)
	}
	t.Setenv("ANDROID_NDK_HOME", "")
	t.Setenv("ANDROID_HOME", sdk1)
	for _, v := range []string{"28.0.1", "29.0.14206865"} {
		if err := os.MkdirAll(filepath.Join(sdk1, "ndk", v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sdk1, "ndk", "not-a-dir"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := FindNDK(); err != nil || filepath.Base(got) != "29.0.14206865" {
		t.Fatalf("FindNDK newest = %q, %v", got, err)
	}
	emptyNDK := filepath.Join(home, "sdk-no-ndk")
	if err := os.MkdirAll(filepath.Join(emptyNDK, "ndk"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", emptyNDK)
	if _, err := FindNDK(); err == nil {
		t.Fatal("FindNDK empty ndk directory should fail")
	}

	// checkJava paths.
	bin := t.TempDir()
	writeExe(t, bin, "java", "exit 0")
	t.Setenv("PATH", bin)
	t.Setenv("JAVA_HOME", "")
	if err := checkJava(); err != nil {
		t.Fatalf("checkJava via PATH: %v", err)
	}
	jh := t.TempDir()
	if err := os.MkdirAll(filepath.Join(jh, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jh, "bin", "java"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("JAVA_HOME", jh)
	if err := checkJava(); err != nil {
		t.Fatalf("checkJava via JAVA_HOME: %v", err)
	}
	t.Setenv("JAVA_HOME", "")
	if err := checkJava(); err == nil {
		t.Fatal("checkJava without a JDK should fail")
	}
}

func TestCompileAndBuildErrorBranches(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPKIT_HOME", filepath.Join(home, ".appkit"))
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_NDK_HOME", "")

	cfg := Default()
	cfg.Name = "Build Coverage"
	cfg.AppID = "com.example.buildcoverage"
	cfg.Go.Dir = "."
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Compile(cfg, root); err == nil {
		t.Fatal("Compile without NDK should fail")
	}

	// SDK with NDK toolchain dir but no clang.
	sdk := filepath.Join(home, "sdk")
	ndk := filepath.Join(sdk, "ndk", DefaultNDKVersion)
	tc := filepath.Join(ndk, "toolchains", "llvm", "prebuilt", hostTag(), "bin")
	if err := os.MkdirAll(tc, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_HOME", sdk)
	if err := Compile(cfg, root); err == nil || !strings.Contains(err.Error(), "NDK clang not found") {
		t.Fatalf("Compile missing clang = %v", err)
	}

	// Fake clang exists, so go build runs and fails cleanly.
	cc := filepath.Join(tc, "aarch64-linux-android24-clang")
	if err := os.WriteFile(cc, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Compile(cfg, root); err == nil {
		t.Fatal("Compile with failing clang should fail")
	}
	// Stale ABI libraries under the scaffold are pruned.
	projDir, err := ProjectScaffoldDir(root)
	if err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(projDir, "app", "src", "main", "jniLibs", "oldabi")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = Compile(cfg, root)
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("Compile did not prune stale ABI libraries")
	}

	// Build early validation error and GenerateOnly error.
	bad := Default()
	bad.ABIs = []string{"mips"}
	if _, err := Build(bad, root, false); err == nil {
		t.Fatal("Build with invalid ABI should fail")
	}
	if _, err := GenerateOnly(bad, root); err == nil {
		t.Fatal("GenerateOnly with invalid ABI should fail")
	}

	// Assemble fails when java is unavailable.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("JAVA_HOME", "")
	if _, err := Assemble(cfg, root, false); err == nil {
		t.Fatal("Assemble without java should fail")
	}
	javaBin := t.TempDir()
	writeExe(t, javaBin, "java", "exit 0")
	t.Setenv("PATH", javaBin)
	// With java present but an unusable APPKIT_HOME, generate fails cleanly.
	if err := os.WriteFile(filepath.Join(home, "not-a-dir"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPKIT_HOME", filepath.Join(home, "not-a-dir"))
	if _, err := Assemble(cfg, root, false); err == nil {
		t.Fatal("Assemble with unusable scaffold home should fail")
	}
}
