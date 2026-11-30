package web

import (
	"github.com/pinn/takesort/internal/capturedate"
	"os"
	"path/filepath"
)

func (f *File) resultDigest() string {
	if f.OutputDigest != "" {
		return f.OutputDigest
	}
	return f.Digest
}

func (s *Service) publishWithDate(src, dst string, f *File) error {
	if !capturedate.Eligible(f.Path) || (f.DateSource != "manual" && f.DateSource != "filename") {
		return s.publish(src, dst, f)
	}
	temp := filepath.Join(filepath.Dir(dst), ".takesort-"+f.ID)
	if f.OutputDigest == "" {
		if err := copyExclusiveContext(s.contextFor(f), src, temp, f, func() error { return s.own(f, temp) }); err != nil {
			return err
		}
		date := f.CaptureTime
		if date.IsZero() {
			date = capturedate.Manual(f.Date, date, f.Path)
		}
		phaseContext(s.contextFor(f), "metadata", 0)
		if err := capturedate.Write(s.contextFor(f), temp, date); err != nil {
			f.MetadataWarning = "Importado sem atualizar a data nos metadados: " + err.Error()
			// Never publish a partially edited copy after a failed write.
			if err = os.Remove(temp); err != nil {
				return err
			}
			f.OutputDigest = f.Digest
			if err = s.persist(f); err != nil {
				return err
			}
			return s.publish(src, dst, f)
		}
		var err error
		f.OutputDigest, err = digestContext(s.contextFor(f), temp)
		if err != nil {
			return err
		}
		if err = s.own(f, temp); err != nil {
			return err
		}
		if err = s.persist(f); err != nil {
			return err
		}
	}
	// Source and result have separate digests; only the result is published.
	if err := s.hardlink(temp, dst); err != nil {
		if !unsupportedLink(err) {
			return err
		}
		result := *f
		result.Digest = f.OutputDigest
		if err = copyExclusiveContext(s.contextFor(f), temp, dst, &result, func() error { return s.own(f, dst) }); err != nil {
			return err
		}
	}
	return s.own(f, dst)
}
