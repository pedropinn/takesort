package web

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

var cachedPreviewName = regexp.MustCompile(`^[0-9a-f]{64}\.(jpg|missing)$`)

// Caller holds the queue mutex. Failed and pending files retain both their own
// fallback image and a shared JPEG image, even if that JPEG was already imported.
func (s *Service) previewNeededLocked(key string) bool {
	for _, f := range s.state.Files {
		if f.Status == StatusDone && f.Error == "" {
			continue
		}
		if ownPreviewKey(f) == key || previewKey(f) == key {
			return true
		}
	}
	return false
}
func (s *Service) previewNeeded(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.previewNeededLocked(key)
}

// Use the same publication lock as generators so a completed import cannot
// have its preview recreated after cleanup. Only cache files are removed.
func (s *Service) cleanupPreviews() error {
	s.previewTrimMu.Lock()
	defer s.previewTrimMu.Unlock()
	if _, err := safePath(s.input, filepath.Join("app", "previews")); err != nil {
		return err
	}
	s.mu.Lock()
	live := map[string]bool{}
	for _, f := range s.state.Files {
		if f.Status != StatusDone || f.Error != "" {
			live[ownPreviewKey(f)] = true
			live[previewKey(f)] = true
		}
	}
	s.mu.Unlock()
	entries, err := os.ReadDir(s.previews)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var result error
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !cachedPreviewName.MatchString(name) {
			continue
		}
		key := name[:64]
		if live[key] {
			continue
		}
		if err := os.Remove(filepath.Join(s.previews, name)); err != nil && !os.IsNotExist(err) {
			result = errors.Join(result, err)
		}
	}
	return result
}
