package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceAndRollback(t *testing.T) {
	dir := t.TempDir()
	install := filepath.Join(dir, "myapp")
	if err := os.WriteFile(install, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceBinary(install, []byte("new binary")); err != nil {
		t.Fatalf("replace: %v", err)
	}
	got, err := os.ReadFile(install)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new binary" {
		t.Fatalf("install = %q, want new binary", got)
	}
	info, err := os.Stat(install)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %o, want 755", info.Mode().Perm())
	}
	old, err := os.ReadFile(install + ".old")
	if err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	if string(old) != "old binary" {
		t.Fatalf("backup = %q, want old binary", old)
	}
	if err := rollbackBinary(install); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	got, _ = os.ReadFile(install)
	if string(got) != "old binary" {
		t.Fatalf("after rollback = %q, want old binary", got)
	}
}

func TestReplaceFreshInstallAndRollbackError(t *testing.T) {
	dir := t.TempDir()
	install := filepath.Join(dir, "fresh")
	if err := replaceBinary(install, []byte("new")); err != nil {
		t.Fatalf("replace fresh: %v", err)
	}
	got, _ := os.ReadFile(install)
	if string(got) != "new" {
		t.Fatalf("install = %q", got)
	}
	if err := rollbackBinary(install); err == nil {
		t.Fatal("expected rollback error when no backup exists")
	}
}
