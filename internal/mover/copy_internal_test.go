package mover

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// os.Link succeeds inside one temp dir, so exercise the cross-device fallback directly.
func TestCopyAndDeletePreservesContentAndModTime(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "clip.mp4")
	dst := filepath.Join(dir, "out", "clip.mp4")
	content := []byte("video content for the copy fallback")
	if err := os.WriteFile(src, content, 0o644); err != nil {
		t.Fatal(err)
	}
	mod := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)
	if err := os.Chtimes(src, mod, mod); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := copyAndDelete(src, dst); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(dst)
	if err != nil || string(got) != string(content) {
		t.Fatalf("content %q, err %v", got, err)
	}
	info, err := os.Stat(dst)
	if err != nil || !info.ModTime().Equal(mod) {
		t.Fatalf("modtime %v, err %v", info.ModTime(), err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("source not removed")
	}
}

func TestCopyAndDeleteNeverOverwritesDestination(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.mp4")
	dst := filepath.Join(dir, "b.mp4")
	if err := os.WriteFile(src, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := copyAndDelete(src, dst); err == nil {
		t.Fatal("existing destination overwritten")
	}

	if got, _ := os.ReadFile(dst); string(got) != "existing" {
		t.Fatalf("destination changed: %q", got)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("source lost")
	}
}
