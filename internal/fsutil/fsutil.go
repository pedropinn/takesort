// Package fsutil holds the small filesystem primitives shared by the import
// pipelines: durable directory sync, content hashing, path containment,
// file identity and no-replace renames.
package fsutil

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SyncDir flushes a directory entry change (create, rename, unlink) to disk.
func SyncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

// HashFile returns the hex SHA-256 of the file's content.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Within reports whether path is root or lies below it. Both paths must be
// absolute or both relative; the comparison is lexical.
func Within(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// WithinAny reports whether path is within any of roots.
func WithinAny(path string, roots []string) bool {
	for _, root := range roots {
		if Within(path, root) {
			return true
		}
	}
	return false
}
