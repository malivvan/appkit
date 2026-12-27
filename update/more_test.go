package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPackageConvenienceApplyVerifyRollback(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	binary := []byte("verified bytes")
	sig := ed25519.Sign(priv, binary)
	opts := Options{PublicKey: pub, InstallPath: filepath.Join(t.TempDir(), "app"), Name: "app"}
	if err := Verify(opts, binary, sig); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if err := Verify(opts, []byte("tampered"), sig); err == nil {
		t.Fatal("Verify accepted tampered data")
	}

	if err := os.WriteFile(opts.InstallPath, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Apply(opts, []byte("new")); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got, _ := os.ReadFile(opts.InstallPath); string(got) != "new" {
		t.Fatalf("Apply wrote %q", got)
	}
	if err := Rollback(opts); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if got, _ := os.ReadFile(opts.InstallPath); string(got) != "old" {
		t.Fatalf("Rollback restored %q", got)
	}

	m := New(opts)
	if err := m.Verify(binary, sig); err != nil {
		t.Fatalf("Manager.Verify: %v", err)
	}
	if err := m.Rollback(); err == nil {
		t.Fatal("Rollback without backup should fail")
	}
	if err := m.Apply(context.Background(), nil); err == nil {
		t.Fatal("Apply(nil) should fail")
	}
	if err := m.Apply(context.Background(), &Release{}); err == nil {
		t.Fatal("Apply(empty release) should fail")
	}
	if _, _, err := m.Download(context.Background(), nil); err == nil {
		t.Fatal("Download(nil) should fail")
	}
	if _, _, err := m.Download(context.Background(), &Release{}); err == nil {
		t.Fatal("Download(empty release) should fail")
	}
	if err := m.ApplyAndRestart(context.Background(), nil); err == nil {
		t.Fatal("ApplyAndRestart(nil) should fail")
	}
	if _, err := Check(context.Background(), Options{}); err == nil {
		t.Fatal("Check without Repo should fail")
	}
	if _, err := Check(context.Background(), Options{Repo: "o/r", Current: "not-a-version"}); err == nil {
		t.Fatal("Check with invalid Current should fail")
	}
}

func TestRestartBinaryAndPaths(t *testing.T) {
	if err := restartBinary(""); err == nil {
		t.Fatal("restartBinary(empty) should fail")
	}
	if err := restartBinary(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("restartBinary(missing) should fail")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "started")
	exe := filepath.Join(dir, "app")
	script := "#!/bin/sh\ntouch " + marker + "\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := restartBinary(exe); err != nil {
		t.Fatalf("restartBinary: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("restarted binary did not run: %v", err)
	}

	if err := replaceBinary("", nil); err == nil {
		t.Fatal("replaceBinary(empty) should fail")
	}
	if err := replaceFile("", ""); err == nil {
		t.Fatal("replaceFile(empty) should fail")
	}
	if err := rollbackBinary(""); err == nil {
		t.Fatal("rollbackBinary(empty) should fail")
	}
	src := filepath.Join(dir, "download.tmp")
	install := filepath.Join(dir, "target")
	if err := os.WriteFile(src, []byte("fresh"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(install, src); err != nil {
		t.Fatalf("replaceFile fresh: %v", err)
	}
	if got, _ := os.ReadFile(install); string(got) != "fresh" {
		t.Fatalf("replaceFile wrote %q", got)
	}
	if got := installPathOf(Options{}); got == "" {
		t.Fatal("installPathOf default returned empty")
	}
	if got := assetName(Options{Name: "app", AssetPattern: "{name}-{version}"}, "1.2.3"); got != "app-1.2.3" {
		t.Fatalf("assetName pattern = %q", got)
	}
	if got := assetName(Options{}, "1.2.3"); got == "" {
		t.Fatal("assetName default returned empty")
	}
	if err := os.WriteFile(install, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	src2 := filepath.Join(dir, "download2.tmp")
	if err := os.WriteFile(src2, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(install, src2); err != nil {
		t.Fatalf("replaceFile over existing: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "badinstall"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
}
