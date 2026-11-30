package web

import (
	"context"
	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/importerr"
	"path/filepath"
	"time"
)

func metadataPending(f *File) bool {
	return (f.Status == "pending" || f.Status == "error") && (!f.MetadataRead || (capturedate.Eligible(f.Path) && !f.DateRead))
}
func (s *Service) enrollMetadata(f *File) {
	active := false
	for _, other := range s.state.Files {
		if s.state.MetadataCycle > 0 && other != f && other.MetadataCycle == s.state.MetadataCycle && metadataPending(other) {
			active = true
			break
		}
	}
	if !active {
		s.state.MetadataCycle++
	}
	f.MetadataCycle = s.state.MetadataCycle
}
func (s *Service) checkMetadata(ctx context.Context, id string) error {
	s.metadataMu.Lock()
	defer s.metadataMu.Unlock()
	s.mu.Lock()
	f := s.state.Files[id]
	if f == nil || !metadataPending(f) || f.MetadataNext.After(s.now()) {
		s.mu.Unlock()
		return nil
	}
	copy := *f
	s.mu.Unlock()
	path, err := safePath(s.input, copy.Path)
	var result capturedate.Metadata
	if err == nil {
		result, err = capturedate.Inspect(ctx, path)
	}
	if ctx.Err() != nil {
		return importerr.Wrap(importerr.MetadataRead, ctx.Err())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f = s.state.Files[id]
	if f == nil || f.MetadataVersion != copy.MetadataVersion || f.Size != copy.Size || !f.Modified.Equal(copy.Modified) || !metadataPending(f) {
		return nil
	}
	f.MetadataAttempts++
	if err != nil {
		f.MetadataErrors = importerr.Details(importerr.Wrap(importerr.MetadataRead, err))
		if f.MetadataAttempts < 2 {
			f.MetadataNext = s.now().Add(2 * time.Second)
			return s.save()
		}
	} else {
		f.Model = result.Model
		f.MetadataErrors = nil
	}
	t, source := result.Date, "metadata"
	if t.IsZero() {
		source = "modtime"
		t = f.Modified
		if named, ok := capturedate.FromName(filepath.Base(path)); ok {
			t = named
			source = "filename"
		}
	}
	resolved := *f
	resolved.Date = t.Format("2006-01-02")
	resolved.DateSource = source
	resolved.CaptureTime = t
	resolved.DateRead = true
	if capturedate.Eligible(f.Path) {
		applyResolvedDate(f, resolved)
	} else {
		f.DateRead = true
	}
	f.MetadataRead = true
	f.MetadataNext = time.Time{}
	s.identify()
	return s.save()
}
