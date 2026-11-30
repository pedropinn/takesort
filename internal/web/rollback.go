package web

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type MoveAttempt struct {
	Files map[string]string `json:"files"`
}

func (s *Service) moveContext() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

func (s *Service) own(f *File, path string) error {
	if f.Attempt == nil {
		return nil
	} // Legacy helpers do not create a journal.
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(s.media, path)
	if err != nil {
		return err
	}
	f.Attempt.Files[rel] = fileIdentity(st)
	return s.persist(f)
}

func (s *Service) rollback(f *File) error {
	if f.Attempt == nil {
		return nil
	}
	src, err := safePath(s.input, f.Path)
	if err != nil {
		return err
	}
	sum, err := digest(src)
	if err != nil || sum != f.Digest {
		return fmt.Errorf("rollback pendente: origem não pôde ser validada: %s", src)
	}
	var failures []error
	// A crash can occur after creation but before its identity was persisted.
	// Such files require review, never speculative deletion.
	for _, rel := range []string{f.Destination, filepath.Join(filepath.Dir(f.Destination), ".takesort-"+f.ID)} {
		if _, known := f.Attempt.Files[rel]; known {
			continue
		}
		path, e := safePath(s.media, rel)
		if e != nil {
			failures = append(failures, e)
			continue
		}
		if _, e = os.Lstat(path); e == nil {
			failures = append(failures, fmt.Errorf("rollback pendente: arquivo sem identidade registrada: %s", path))
		} else if !os.IsNotExist(e) {
			failures = append(failures, e)
		}
	}
	for rel, identity := range f.Attempt.Files {
		path, e := safePath(s.media, rel)
		if e != nil {
			failures = append(failures, e)
			continue
		}
		st, e := os.Lstat(path)
		if os.IsNotExist(e) {
			delete(f.Attempt.Files, rel)
			continue
		}
		if e != nil {
			failures = append(failures, e)
			continue
		}
		if identity == "" || !st.Mode().IsRegular() || fileIdentity(st) != identity {
			failures = append(failures, fmt.Errorf("rollback pendente: identidade divergente: %s", path))
			continue
		}
		if e = os.Remove(path); e == nil {
			e = syncDir(filepath.Dir(path))
		}
		if e != nil {
			failures = append(failures, fmt.Errorf("limpeza falhou em %s: %w", path, e))
		} else {
			delete(f.Attempt.Files, rel)
		}
	}
	if len(failures) == 0 {
		f.Attempt = nil
	}
	return errors.Join(failures...)
}

type contextReader struct {
	ctx    context.Context
	reader interface{ Read([]byte) (int, error) }
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(p)
	advanceProgress(r.ctx, n)
	return n, err
}
