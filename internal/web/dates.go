package web

import (
	"context"
	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/importerr"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinn/takesort/internal/dateextract"
)

const (
	dateFilename = "filename"
	dateModtime  = "modtime"
	dateManual   = "manual"
	dateLegacy   = "legacy"
)

func automaticDate(path string, modified time.Time) (string, string) {
	if day, ok := dateextract.ExtractDate(filepath.Base(path)); ok {
		return day.Format("2006-01-02"), dateFilename
	}
	return modified.Format("2006-01-02"), dateModtime
}

// Old records do not distinguish a manual correction from a cached date.
// Only pending CAM files have an explicitly authorized legacy migration.
func refreshDate(f *File) {
	if f.DateSource == "" {
		f.DateSource = dateLegacy
	}
	switch f.Status {
	case "pending", "error", "unstable":
	default:
		return
	}
	if f.DateSource == "metadata" || f.DateSource == dateManual {
		return
	}
	if f.DateSource == dateLegacy {
		if !strings.HasPrefix(strings.ToUpper(filepath.Base(f.Path)), "CAM_") {
			return
		}
		if _, ok := dateextract.ExtractDate(filepath.Base(f.Path)); !ok {
			return
		}
	}
	f.Date, f.DateSource = automaticDate(f.Path, f.Modified)
}

func (s *Service) resolveDate(f *File, path string) {
	if !capturedate.Eligible(path) || f.DateRead {
		return
	}
	t, source := capturedate.Resolve(s.moveContext(), path, f.Modified)
	if f.DateSource == dateManual {
		if source == "modtime" {
			t = time.Time{}
		}
		f.CaptureTime = capturedate.Manual(f.Date, t, path)
	} else {
		f.Date = t.Format("2006-01-02")
		f.DateSource = source
		f.CaptureTime = t
	}
	f.DateRead = true
}

// Metadata reads use detached records so they never hold the queue mutex.
func applyResolvedDate(f *File, resolved File) {
	if f.DateSource == dateManual {
		previous := resolved.CaptureTime
		if resolved.DateSource == dateModtime {
			previous = time.Time{}
		}
		f.CaptureTime = capturedate.Manual(f.Date, previous, f.Path)
	} else {
		f.Date = resolved.Date
		f.DateSource = resolved.DateSource
		f.CaptureTime = resolved.CaptureTime
	}
	f.DateRead = resolved.DateRead
}
func (s *Service) prepareDates(ctx context.Context, ids []string) error {
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return importerr.Wrap(importerr.MetadataRead, err)
		}
		s.mu.Lock()
		f := s.state.Files[id]
		if f == nil || f.DateRead || !capturedate.Eligible(f.Path) || (f.Status != "pending" && f.Status != "error") {
			s.mu.Unlock()
			continue
		}
		snapshot := *f
		s.mu.Unlock()
		path, err := safePath(s.input, snapshot.Path)
		if err != nil {
			return err
		}
		s.resolveDate(&snapshot, path)
		if err = ctx.Err(); err != nil {
			return importerr.Wrap(importerr.MetadataRead, err)
		}
		s.mu.Lock()
		f = s.state.Files[id]
		if f == nil || f.Size != snapshot.Size || !f.Modified.Equal(snapshot.Modified) || (f.Status != "pending" && f.Status != "error") {
			s.mu.Unlock()
			return importerr.New(importerr.SourceChanged, "arquivo mudou durante a leitura de metadados; revise novamente")
		}
		if !f.DateRead {
			applyResolvedDate(f, snapshot)
		}
		s.mu.Unlock()
	}
	return nil
}
