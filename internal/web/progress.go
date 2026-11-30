package web

import (
	"context"
	"time"
)

type ImportEntry struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Delete bool   `json:"delete"`
	Status string `json:"status"`
}
type ImportSession struct {
	ID        string                 `json:"id"`
	Started   time.Time              `json:"started"`
	Dismissed bool                   `json:"dismissed"`
	Entries   map[string]ImportEntry `json:"entries"`
}
type ProgressAmount struct {
	Count int   `json:"count"`
	Bytes int64 `json:"bytes"`
}
type CurrentProgress struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Stage string `json:"stage"`
	Bytes int64  `json:"bytes"`
	Total int64  `json:"total"`
}
type ImportProgress struct {
	ID              string          `json:"id"`
	Visible         bool            `json:"visible"`
	Active          bool            `json:"active"`
	Total           ProgressAmount  `json:"total"`
	Done            ProgressAmount  `json:"done"`
	Remaining       ProgressAmount  `json:"remaining"`
	Failed          ProgressAmount  `json:"failed"`
	Discards        ProgressAmount  `json:"discards"`
	Discarded       ProgressAmount  `json:"discarded"`
	DiscardFailures int             `json:"discardFailures"`
	Current         CurrentProgress `json:"current"`
}

func sessionActive(session *ImportSession) bool {
	if session == nil {
		return false
	}
	for _, e := range session.Entries {
		if e.Status == "queued" || e.Status == "moving" {
			return true
		}
	}
	return false
}

// Called with the state lock held. Completed sessions never follow later edits.
func (s *Service) enrollProgress(ids []string) {
	if len(ids) == 0 {
		return
	}
	session := s.state.ImportSession
	if !sessionActive(session) {
		session = &ImportSession{ID: newID(), Started: s.now(), Entries: map[string]ImportEntry{}}
		s.state.ImportSession = session
	}
	for _, id := range ids {
		f := s.state.Files[id]
		if f == nil {
			continue
		}
		session.Entries[id] = ImportEntry{ID: id, Path: f.Path, Size: f.Size, Delete: f.Destination == "DELETE", Status: f.Status}
	}
}
func (s *Service) finishProgress(f *File) {
	session := s.state.ImportSession
	if session == nil {
		return
	}
	e, ok := session.Entries[f.ID]
	if !ok {
		return
	}
	e.Status = f.Status
	session.Entries[f.ID] = e
}

// Cache the durable summary independently of the queue lock. The lightweight
// endpoint remains available during scanning, saving, and metadata inspection.
func (s *Service) refreshProgress() {
	view := ImportProgress{}
	session := s.state.ImportSession
	if session != nil {
		view.ID = session.ID
		view.Visible = !session.Dismissed
		view.Active = sessionActive(session)
		for _, e := range session.Entries {
			if e.Delete {
				view.Discards.Count++
				if e.Status == "done" {
					view.Discarded.Count++
				}
				if e.Status == "error" {
					view.DiscardFailures++
				}
				continue
			}
			view.Total.Count++
			view.Total.Bytes += e.Size
			amount := &view.Remaining
			if e.Status == "done" {
				amount = &view.Done
			} else if e.Status == "error" {
				amount = &view.Failed
			}
			amount.Count++
			amount.Bytes += e.Size
		}
	}
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	if view.Active && s.progressView.ID == view.ID {
		entry := session.Entries[s.progressView.Current.ID]
		if entry.Status == "queued" || entry.Status == "moving" {
			view.Current = s.progressView.Current
		}
	}
	s.progressView = view
}

type progressKey struct{}
type progressTracker struct {
	s        *Service
	id, path string
}

func (s *Service) contextFor(f *File) context.Context {
	return context.WithValue(s.moveContext(), progressKey{}, progressTracker{s, f.ID, f.Path})
}
func phaseContext(ctx context.Context, stage string, total int64) context.Context {
	if tracker, ok := ctx.Value(progressKey{}).(progressTracker); ok {
		tracker.s.progressMu.Lock()
		tracker.s.progressView.Current = CurrentProgress{ID: tracker.id, Path: tracker.path, Stage: stage, Total: total}
		tracker.s.progressMu.Unlock()
	}
	return ctx
}
func advanceProgress(ctx context.Context, n int) {
	if tracker, ok := ctx.Value(progressKey{}).(progressTracker); ok {
		tracker.s.progressMu.Lock()
		current := &tracker.s.progressView.Current
		if current.ID == tracker.id {
			current.Bytes += int64(n)
			if current.Total > 0 && current.Bytes > current.Total {
				current.Bytes = current.Total
			}
		}
		tracker.s.progressMu.Unlock()
	}
}
