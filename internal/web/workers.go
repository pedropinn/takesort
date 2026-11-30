package web

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"time"
)

func signalWorker(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}
func (s *Service) wakeWorkers() { signalWorker(s.previewWake); signalWorker(s.metadataWake) }
func (s *Service) importQueued() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.state.Files {
		if f.Status == "queued" || f.Status == "moving" {
			return true
		}
	}
	return false
}

func (s *Service) metadataWorker(ctx context.Context) {
	for ctx.Err() == nil {
		s.mu.Lock()
		ready := false
		delay := time.Hour
		now := s.now()
		for _, f := range s.state.Files {
			if !metadataPending(f) {
				continue
			}
			if !f.MetadataNext.After(now) {
				ready = true
				break
			}
			if d := f.MetadataNext.Sub(now); d < delay {
				delay = d
			}
		}
		s.mu.Unlock()
		if ready {
			s.metadataOne(ctx)
			continue
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
		case <-s.metadataWake:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func previewBytes(cache string) int64 {
	entries, _ := os.ReadDir(cache)
	var total int64
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".jpg" {
			continue
		}
		if st, err := e.Info(); err == nil {
			total += st.Size()
		}
	}
	return total
}

func (s *Service) previewWorker(ctx context.Context) {
	// One entry per current file, rather than an unbounded queue of versions.
	seen := map[string]string{}
	cache := filepath.Join(s.data, "previews")
	spent := previewBytes(cache)
	limit := s.previewLimit
	if limit <= 0 {
		limit = 512 << 20
	}
	for ctx.Err() == nil {
		s.mu.Lock()
		files := []File{}
		for id := range seen {
			if s.state.Files[id] == nil {
				delete(seen, id)
			}
		}
		for _, f := range s.state.Files {
			if (f.Status == "pending" || f.Status == "error") && (f.Kind == "photos" || f.Kind == "videos" || f.Kind == "proxy") && seen[f.ID] != previewKey(f) {
				files = append(files, *f)
			}
		}
		s.mu.Unlock()
		sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
		if used := previewBytes(cache); used > spent {
			spent = used
		}
		for _, f := range files {
			if ctx.Err() != nil || s.importQueued() || spent >= limit {
				break
			}
			dest := filepath.Join(cache, previewKey(&f)+".jpg")
			_, before := os.Stat(dest)
			path, processed, _ := s.ensurePreview(ctx, f, true)
			if !processed {
				break
			}
			seen[f.ID] = previewKey(&f)
			if os.IsNotExist(before) && path != "" {
				if st, err := os.Stat(path); err == nil {
					spent += st.Size()
				}
			}
		}
		// Signals coalesce; the timeout also retries a generation slot yielded to HTTP.
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
		case <-s.previewWake:
		case <-timer.C:
		}
		timer.Stop()
	}
}
