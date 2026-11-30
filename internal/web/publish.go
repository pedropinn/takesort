package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// EPERM is returned by Windows-mounted filesystems for unsupported hard links.
// EACCES, ENOSPC and EEXIST are deliberately not treated as unsupported features.
func unsupportedLink(err error) bool {
	return errors.Is(err, syscall.EXDEV) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.ENOSYS)
}
func (s *Service) hardlink(src, dst string) error {
	if s.link != nil {
		return s.link(src, dst)
	}
	return os.Link(src, dst)
}
func copyExclusive(src, dst string, modifiedFile *File) (err error) {
	return copyExclusiveContext(context.Background(), src, dst, modifiedFile, nil)
}
func copyExclusiveContext(ctx context.Context, src, dst string, modifiedFile *File, created func() error) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
	if err != nil {
		return err
	}
	identity, err := out.Stat()
	if err != nil {
		_ = out.Close()
		return err
	}
	defer func() {
		_ = out.Close()
		if err != nil {
			if st, e := os.Lstat(dst); e == nil && os.SameFile(identity, st) {
				err = errors.Join(err, os.Remove(dst))
			}
		}
	}()
	if created != nil {
		if err = created(); err != nil {
			return err
		}
	}
	info, statErr := in.Stat()
	if statErr != nil {
		return statErr
	}
	ctx = phaseContext(ctx, "copying", info.Size())
	if _, err = io.Copy(out, contextReader{ctx, in}); err != nil {
		return err
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	sum, err := digestContext(ctx, dst)
	if err != nil {
		return err
	}
	if sum != modifiedFile.Digest {
		return errors.New("verificação da cópia falhou; origem preservada")
	}
	if err = os.Chtimes(dst, modifiedFile.Modified, modifiedFile.Modified); err != nil {
		return err
	}
	return nil
}
func (s *Service) publish(src, dst string, f *File) error {
	err := s.hardlink(src, dst)
	if err == nil {
		return s.own(f, dst)
	}
	if !unsupportedLink(err) {
		return err
	}
	rename := renameNoReplace
	if s.renameNoReplace != nil {
		rename = s.renameNoReplace
	}
	if err = rename(src, dst); err == nil {
		return s.own(f, dst)
	}
	if !unsupportedLink(err) && !errors.Is(err, syscall.EINVAL) {
		return err
	}
	temp := filepath.Join(filepath.Dir(dst), ".takesort-"+f.ID)
	if st, e := os.Lstat(temp); e == nil {
		if !st.Mode().IsRegular() {
			return errors.New("temporário não é um arquivo regular")
		}
		sum, e := digest(temp)
		if e != nil {
			return e
		}
		if sum != f.Digest {
			return fmt.Errorf("temporário divergente preservado para revisão: %s", temp)
		}
	} else if os.IsNotExist(e) {
		if e = copyExclusiveContext(s.contextFor(f), src, temp, f, func() error { return s.own(f, temp) }); e != nil {
			return e
		}
	} else {
		return e
	}
	if err = s.hardlink(temp, dst); err != nil {
		if !unsupportedLink(err) {
			return err
		}

		if err = rename(temp, dst); err != nil {
			if !unsupportedLink(err) && !errors.Is(err, syscall.EINVAL) {
				return err
			}
			// The exclusive fallback may expose an incomplete destination after a crash.
			// Recovery verifies its digest and never removes the source on mismatch.
			if err = copyExclusiveContext(s.contextFor(f), temp, dst, f, func() error { return s.own(f, dst) }); err != nil {
				return err
			}
		}
	}
	if err = s.own(f, dst); err != nil {
		return err
	}
	if err = syncDir(filepath.Dir(dst)); err != nil {
		return err
	}
	if err = os.Remove(temp); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
