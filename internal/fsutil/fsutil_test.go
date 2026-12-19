package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestWithin(t *testing.T) {
	sep := string(filepath.Separator)
	root := sep + filepath.Join("media", "temp")
	for path, want := range map[string]bool{
		root:                                   true,
		filepath.Join(root, "a", "b"):          true,
		sep + filepath.Join("media", "temp2"):  false,
		sep + "media":                          false,
		filepath.Join(root, "..", "elsewhere"): false,
	} {
		if got := Within(path, root); got != want {
			t.Errorf("Within(%q) = %v, want %v", path, got, want)
		}
	}
	if !WithinAny(filepath.Join(root, "x"), []string{sep + "other", root}) || WithinAny(sep+"x", []string{root}) {
		t.Fatal("WithinAny")
	}
}

func TestHashFileAndSyncDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	if err := os.WriteFile(path, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, err := HashFile(path)
	if err != nil || sum != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatal(sum, err)
	}
	if err := SyncDir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := HashFile(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing file hashed")
	}
}

func TestRenameNoReplace(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("renameat2 is Linux-only")
	}
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte(p), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := RenameNoReplace(a, b); !errors.Is(err, syscall.EEXIST) {
		t.Fatal("existing destination replaced:", err)
	}
	info, err := os.Stat(a)
	if err != nil || Identity(info) == "" {
		t.Fatal("identity", err)
	}
	if err := RenameNoReplace(a, filepath.Join(dir, "c")); err != nil {
		t.Fatal(err)
	}
}
