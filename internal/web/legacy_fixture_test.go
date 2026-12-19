package web

import (
	"os"
	"path/filepath"
	"time"

	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/importerr"
)

// publishWithDate reproduces the pre-queue publication that edited dates during
// import. Production no longer does this (date edits run before imports via
// date_edit.go), but state written by it must still recover, so tests use this
// fixture to create that state.
func (s *Service) publishWithDate(src, dst string, f *File) error {
	if !capturedate.Eligible(f.Path) || (f.DateSource != "manual" && f.DateSource != "filename") {
		return s.publish(src, dst, f)
	}
	temp := filepath.Join(filepath.Dir(dst), ".takesort-"+f.ID)
	if f.OutputDigest == "" {
		if err := copyExclusiveContext(s.contextFor(f), src, temp, f, func() error { return s.own(f, temp) }); err != nil {
			return importerr.Wrap(importerr.IdentityRecord, err)
		}
		date := f.CaptureTime
		if date.IsZero() {
			date = capturedate.Manual(f.Date, date, f.Path)
		}
		phaseContext(s.contextFor(f), "metadata", 0)
		if err := editInPlace(s, f, temp, date); err != nil {
			f.WarningDetails = importerr.Details(err)
			f.MetadataWarning = "Importado sem atualizar a data nos metadados: " + err.Error()
			// Never publish a partially edited copy after a failed write.
			if err = os.Remove(temp); err != nil {
				return importerr.Wrap(importerr.TemporaryRemove, err)
			}
			f.OutputDigest = f.Digest
			if err = s.persist(f); err != nil {
				return importerr.Wrap(importerr.StatePersist, err)
			}
			return s.publish(src, dst, f)
		}
		var err error
		f.OutputDigest, err = digestContext(s.contextFor(f), temp)
		if err != nil {
			return importerr.Wrap(importerr.StatePersist, err)
		}
		if err = s.own(f, temp); err != nil {
			return importerr.Wrap(importerr.IdentityRecord, err)
		}
		if err = s.persist(f); err != nil {
			return importerr.Wrap(importerr.StatePersist, err)
		}
	}
	// Source and result have separate digests; only the result is published.
	if err := s.hardlink(temp, dst); err != nil {
		if !unsupportedLink(err) {
			return importerr.Wrap(importerr.PublishLink, err)
		}
		result := *f
		result.Digest = f.OutputDigest
		if err = copyExclusiveContext(s.contextFor(f), temp, dst, &result, func() error { return s.own(f, dst) }); err != nil {
			return importerr.Wrap(importerr.IdentityRecord, err)
		}
	}
	return s.own(f, dst)
}

// editInPlace writes date into path through an independent output, as the
// legacy importer did with its private staging copy.
func editInPlace(s *Service, f *File, path string, date time.Time) error {
	out := path + ".edit"
	if err := capturedate.WriteTo(s.contextFor(f), path, out, date); err != nil {
		_ = os.Remove(out)
		return err
	}
	return os.Rename(out, path)
}
