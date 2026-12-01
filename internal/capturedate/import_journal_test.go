package capturedate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFailedRegistrationPreservesOriginal(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "p.JPG")
	dst := filepath.Join(root, "out", "p.JPG")
	original := []byte("media without writable metadata")
	if err := os.WriteFile(src, original, 0640); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("catalog unavailable")
	called := false
	_, err := ImportRegistered(context.Background(), src, dst, time.Now(), func(string) error { called = true; return failed })
	if !called || !errors.Is(err, failed) {
		t.Fatal(called, err)
	}
	content, err := os.ReadFile(src)
	if err != nil || string(content) != string(original) {
		t.Fatal(string(content), err)
	}
}
