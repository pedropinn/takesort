package web

import (
	"context"
	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/importerr"
	"reflect"
	"sort"
	"sync/atomic"
	"time"
)

type ImportEntry struct {
	Errors []importerr.Detail `json:"errors,omitempty"`
	ID     string             `json:"id"`
	Path   string             `json:"path"`
	Size   int64              `json:"size"`
	Delete bool               `json:"delete"`
	Status Status             `json:"status"`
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
type MetadataDayProgress struct {
	Date   string `json:"date"`
	Total  int    `json:"total"`
	Done   int    `json:"done"`
	Failed int    `json:"failed"`
	Active bool   `json:"active"`
}
type MetadataProgress struct {
	Days   []MetadataDayProgress `json:"days"`
	Total  int                   `json:"total"`
	Done   int                   `json:"done"`
	Failed int                   `json:"failed"`
	Active bool                  `json:"active"`
}
type ImportProgress struct {
	Metadata         MetadataProgress `json:"metadata"`
	FailuresRevision uint64           `json:"failuresRevision"`
	Revision         uint64           `json:"revision"`
	ID               string           `json:"id"`
	Visible          bool             `json:"visible"`
	Active           bool             `json:"active"`
	Total            ProgressAmount   `json:"total"`
	Done             ProgressAmount   `json:"done"`
	Remaining        ProgressAmount   `json:"remaining"`
	Failed           ProgressAmount   `json:"failed"`
	Discards         ProgressAmount   `json:"discards"`
	Discarded        ProgressAmount   `json:"discarded"`
	DiscardFailures  int              `json:"discardFailures"`
	Current          CurrentProgress  `json:"current"`
}

func sessionActive(session *ImportSession) bool {
	if session == nil {
		return false
	}
	for _, e := range session.Entries {
		if e.Status == StatusQueued || e.Status == StatusMoving {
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
		session.Entries[id] = ImportEntry{ID: id, Path: f.Path, Size: f.Size, Delete: f.Destination == deleteDestination, Status: f.Status}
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
	e.Errors = f.ErrorDetails
	if e.Status == StatusError && len(e.Errors) == 0 {
		e.Errors = importerr.Legacy(f.Error)
	}
	session.Entries[f.ID] = e
}

// Cache the durable summary independently of the queue lock. The lightweight
// endpoint remains available during scanning, saving, and metadata inspection.
func (s *Service) refreshProgress() {
	view := ImportProgress{Revision: s.progressRevision.Add(1)}
	failures := []FailureDetail{}
	session := s.state.ImportSession
	if session != nil {
		view.ID = session.ID
		view.Visible = !session.Dismissed
		view.Active = sessionActive(session)
		for _, e := range session.Entries {
			if e.Status == StatusError {
				details := e.Errors
				if len(details) == 0 {
					message := ""
					if f := s.state.Files[e.ID]; f != nil {
						message = f.Error
					}
					details = importerr.Legacy(message)
				}
				failures = append(failures, FailureDetail{e.Path, details})
			}
			if e.Delete {
				view.Discards.Count++
				if e.Status == StatusDone {
					view.Discarded.Count++
				}
				if e.Status == StatusError {
					view.DiscardFailures++
				}
				continue
			}
			view.Total.Count++
			view.Total.Bytes += e.Size
			amount := &view.Remaining
			switch e.Status {
			case StatusDone:
				amount = &view.Done
			case StatusError:
				amount = &view.Failed
			}
			amount.Count++
			amount.Bytes += e.Size
		}
	}
	days := map[string]*MetadataDayProgress{}
	for _, f := range s.state.Files {
		if f.Status == StatusDone || auxiliaryKind(f.Kind) {
			continue
		}
		day := days[f.Date]
		if day == nil {
			day = &MetadataDayProgress{Date: f.Date}
			days[f.Date] = day
		}
		day.Total++
		complete := (f.MetadataRead && (!capturedate.Eligible(f.Path) || f.DateRead)) || f.Status == StatusMissing
		if complete {
			day.Done++
			if len(f.MetadataErrors) > 0 || f.Status == StatusMissing {
				day.Failed++
			}
		}
	}
	for _, day := range days {
		day.Active = day.Done < day.Total
		view.Metadata.Days = append(view.Metadata.Days, *day)
	}
	sort.Slice(view.Metadata.Days, func(i, j int) bool { return view.Metadata.Days[i].Date < view.Metadata.Days[j].Date })
	for _, f := range s.state.Files {
		if f.MetadataCycle == s.state.MetadataCycle && f.MetadataCycle > 0 {
			view.Metadata.Total++
			if !metadataPending(f) {
				view.Metadata.Done++
				if len(f.MetadataErrors) > 0 {
					view.Metadata.Failed++
				}
			}
		}
	}
	view.Metadata.Active = view.Metadata.Total > view.Metadata.Done
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	if view.Active && s.progressView.ID == view.ID {
		entry := session.Entries[s.progressView.Current.ID]
		if entry.Status == StatusQueued || entry.Status == StatusMoving {
			view.Current = s.progressView.Current
		}
	}
	sort.Slice(failures, func(i, j int) bool { return failures[i].Path < failures[j].Path })
	view.FailuresRevision = s.progressView.FailuresRevision
	if !reflect.DeepEqual(failures, s.progressFailures) {
		view.FailuresRevision++
	}
	s.progressView = view
	s.progressFailures = failures
}

type progressKey struct{}
type progressTracker struct {
	s        *Service
	id, path string
}

func (s *Service) contextFor(f *File) context.Context {
	return context.WithValue(s.moveContext(), progressKey{}, progressTracker{s, f.ID, f.Path})
}

type counterKey struct{}

func phaseContext(ctx context.Context, stage string, total int64) context.Context {
	if tracker, ok := ctx.Value(progressKey{}).(progressTracker); ok {
		counter := &atomic.Int64{}
		tracker.s.progressMu.Lock()
		tracker.s.progressCounter = counter
		tracker.s.progressView.Current = CurrentProgress{ID: tracker.id, Path: tracker.path, Stage: stage, Total: total}
		tracker.s.progressMu.Unlock()
		return context.WithValue(ctx, counterKey{}, counter)
	}
	return ctx
}
func advanceProgress(ctx context.Context, n int) {
	if counter, ok := ctx.Value(counterKey{}).(*atomic.Int64); ok {
		counter.Add(int64(n))
	}
}
func (s *Service) snapshotProgress() ImportProgress {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	p := s.progressView
	if p.Current.ID != "" && s.progressCounter != nil {
		p.Current.Bytes = s.progressCounter.Load()
		if p.Current.Total > 0 && p.Current.Bytes > p.Current.Total {
			p.Current.Bytes = p.Current.Total
		}
	}
	return p
}

type FailureDetail struct {
	Path   string             `json:"path"`
	Errors []importerr.Detail `json:"errors"`
}
