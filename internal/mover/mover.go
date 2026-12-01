package mover

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/pinn/takesort/internal/classifier"
	"github.com/pinn/takesort/internal/layout"
	"github.com/pinn/takesort/internal/safepath"
)

// BuildDestPath returns the initial adaptive destination for one media type.
// Callers importing into an existing group must also consult its layout catalog.
func BuildDestPath(mediaDir string, date time.Time, kind classifier.FileType) string {
	profile := layout.Profile{}
	profile.Include(kind)
	return filepath.Join(mediaDir, date.Format("2006"), date.Format("2006-01-02"), profile.Folder(kind))
}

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

// copyAndDelete copies src to dst preserving permissions, then removes src.
func copyAndDelete(src, dst string) error {
	original, err := fileHash(src)
	if err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	after, err := fileHash(src)
	if err != nil {
		return err
	}
	copied, err := fileHash(dst)
	if err != nil {
		return err
	}
	if !bytes.Equal(original, after) || !bytes.Equal(original, copied) {
		return fmt.Errorf("copy verification failed; source preserved")
	}
	if err = os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil {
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

// copyFile copies the content of src to dst with restrictive permissions.
func copyFile(src, dst string) error {
	if safepath.IsSymlink(src) {
		return fmt.Errorf("refusing to copy symlink: %s", src)
	}

	srcFile, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open source: %w", err)
	}
	defer func() { _ = srcFile.Close() }()

	dstFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o640)
	if err != nil {
		return fmt.Errorf("create dest: %w", err)
	}
	defer func() { _ = dstFile.Close() }()

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		return fmt.Errorf("copy content: %w", err)
	}

	if err := dstFile.Sync(); err != nil {
		return err
	}
	if err := dstFile.Close(); err != nil {
		return fmt.Errorf("close dest: %w", err)
	}
	return nil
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
