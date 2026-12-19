package mover

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/pinn/takesort/internal/safepath"
)

// MoveFile publishes without replacing an existing destination.
func MoveFile(src string, destDir string) error {
	return MoveFileNamed(src, destDir, filepath.Base(src))
}

// MoveFileNamed preserves the original source name until exclusive publication.
func MoveFileNamed(src, destDir, name string) error {
	if filepath.Base(name) != name || name == "." || name == ".." {
		return fmt.Errorf("invalid destination name")
	}
	if safepath.IsSymlink(src) {
		return fmt.Errorf("refusing to move symlink: %s", src)
	}
	if err := os.MkdirAll(destDir, 0750); err != nil {
		return fmt.Errorf("create dest dir: %w", err)
	}
	dst := filepath.Join(destDir, name)
	if err := os.Link(src, dst); err == nil {
		if err = syncDirectory(destDir); err != nil {
			return err
		}
		if err = os.Remove(src); err != nil {
			return err
		}
		return syncDirectory(filepath.Dir(src))
	} else if os.IsExist(err) {
		return err
	}
	return copyAndDelete(src, dst)
}

// copyAndDelete copies src to dst, verifies the copy and only then removes src.
// The source digest is computed while copying, so the data is read once from
// the source and once from the destination.
func copyAndDelete(src, dst string) error {
	before, err := os.Stat(src)
	if err != nil {
		return err
	}
	original, err := copyFile(src, dst)
	if err != nil {
		return err
	}
	after, err := os.Stat(src)
	if err != nil {
		return err
	}
	copied, err := fileHash(dst)
	if err != nil {
		return err
	}
	unchanged := after.Size() == before.Size() && after.ModTime().Equal(before.ModTime())
	if !unchanged || !bytes.Equal(original, copied) {
		return fmt.Errorf("copy verification failed; source preserved")
	}
	if err = os.Chtimes(dst, before.ModTime(), before.ModTime()); err != nil {
		return err
	}
	if err = syncDirectory(filepath.Dir(dst)); err != nil {
		return err
	}
	if err := os.Remove(src); err != nil {
		return fmt.Errorf("remove source after copy: %w", err)
	}
	return syncDirectory(filepath.Dir(src))
}

// copyFile copies src to a new dst with restrictive permissions and returns
// the SHA-256 of the bytes read from src.
func copyFile(src, dst string) ([]byte, error) {
	if safepath.IsSymlink(src) {
		return nil, fmt.Errorf("refusing to copy symlink: %s", src)
	}

	srcFile, err := os.Open(src)
	if err != nil {
		return nil, fmt.Errorf("open source: %w", err)
	}
	defer func() { _ = srcFile.Close() }()

	dstFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o640)
	if err != nil {
		return nil, fmt.Errorf("create dest: %w", err)
	}
	defer func() { _ = dstFile.Close() }()

	h := sha256.New()
	if _, err := io.Copy(dstFile, io.TeeReader(srcFile, h)); err != nil {
		return nil, fmt.Errorf("copy content: %w", err)
	}
	if err := dstFile.Sync(); err != nil {
		return nil, err
	}
	if err := dstFile.Close(); err != nil {
		return nil, fmt.Errorf("close dest: %w", err)
	}
	return h.Sum(nil), nil
}

func fileHash(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return h.Sum(nil), err
}

func syncDirectory(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}
