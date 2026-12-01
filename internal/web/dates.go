package web

import (
	"context"
	"github.com/pinn/takesort/internal/capturedate"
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
	if capturedate.IsDJI(path, capturedate.Metadata{}) {
		return modified.In(capturedate.Location()).Format("2006-01-02"), dateModtime
	}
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

// Metadata reads use detached records so they never hold the queue mutex.
func applyResolvedDate(f *File, resolved File) {
	if f.DateSource == dateManual {
		previous := resolved.CaptureTime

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
		for {
			s.mu.Lock()
			f := s.state.Files[id]
			pending := f != nil && metadataPending(f)
			var next time.Time
			if f != nil {
				next = f.MetadataNext
			}
			s.mu.Unlock()
			if !pending {
				break
			}
			if wait := next.Sub(s.now()); wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
			s.mu.Lock()
			if current := s.state.Files[id]; current != nil && current.MetadataNext.Equal(next) {
				current.MetadataNext = time.Time{}
			}
			s.mu.Unlock()
			if err := s.checkMetadata(ctx, id); err != nil {
				return err
			}
		}
	}
	return nil
}
