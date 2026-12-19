package web

import (
	"log/slog"
	"time"
)

const (
	// DefaultDoneRetention keeps imported files visible for a week.
	DefaultDoneRetention = 7 * 24 * time.Hour
	// DefaultPreviewCacheBytes bounds the preview cache.
	DefaultPreviewCacheBytes int64 = 512 << 20
	maxNotifications               = 200
)

// Settings tunes the review queue; zero values select the defaults.
type Settings struct {
	PreviewCacheBytes int64
	// DoneRetention is how long imported files stay in the state. Negative
	// keeps them forever.
	DoneRetention time.Duration
}

// doneSince reports when f was imported. Records written before DoneAt
// existed fall back to FirstSeen, which is never later than the import.
func doneSince(f *File) time.Time {
	if !f.DoneAt.IsZero() {
		return f.DoneAt
	}
	return f.FirstSeen
}

// pruneHistory bounds state growth by forgetting imported files after the
// retention period. Nothing is forgotten while an import runs or the inbox
// cleanup is still armed, because both read the records of imported originals
// (Sony sidecars, for example). Imports the layout catalog does not know yet
// are adopted first, so day folders keep adapting around them.
// Caller holds the state lock.
func (s *Service) pruneHistory() {
	if n := len(s.state.Notifications); n > maxNotifications {
		s.state.Notifications = append([]Notification(nil), s.state.Notifications[n-maxNotifications:]...)
	}
	if s.doneRetention < 0 || s.state.CleanupArmed || sessionActive(s.state.ImportSession) {
		return
	}
	now := s.now()
	expired := []string{}
	for id, f := range s.state.Files {
		if f.Status == StatusDone && now.Sub(doneSince(f)) > s.doneRetention {
			expired = append(expired, id)
		}
	}
	if len(expired) == 0 {
		return
	}
	seeds := s.layoutSeeds()
	if err := s.layout.Adopt(seeds); err != nil {
		slog.Warn("history prune postponed", "error", err)
		return
	}
	for _, id := range expired {
		delete(s.state.Files, id)
	}
}
