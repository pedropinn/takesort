package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/pinn/takesort/internal/fsutil"
	"github.com/pinn/takesort/internal/importerr"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pinn/takesort/internal/appdata"
	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/layout"
)

type PlanItem struct {
	Warnings       []importerr.Detail `json:"warnings,omitempty"`
	Group          string             `json:"group,omitempty"`
	Profile        layout.Profile     `json:"profile,omitempty"`
	Moves          []layout.Move      `json:"moves,omitempty"`
	LayoutRevision string             `json:"layoutRevision,omitempty"`
	ID             string             `json:"id"`
	Source         string             `json:"source"`
	Destination    string             `json:"destination"`
	Action         string             `json:"action"`
	Error          string             `json:"error"`
	ErrorDetails   []importerr.Detail `json:"errorDetails,omitempty"`
}

func (s *Service) plan(o Options) ([]PlanItem, error) {
	if filepath.IsAbs(o.Subfolder) {
		return nil, importerr.New(importerr.InvalidPath, "subpasta precisa ser relativa")
	}
	if _, e := safePath(s.media, o.Subfolder); e != nil {
		return nil, importerr.Wrap(importerr.InvalidPath, e)
	}
	switch o.Layout {
	case "", "default", "none", "type", "camera", "type/camera", "camera/type":
	default:
		return nil, importerr.New(importerr.InvalidOptions, "organização inválida")
	}
	for _, v := range o.Descriptions {
		if e := component(strings.TrimSpace(v)); e != nil {
			return nil, importerr.Wrap(importerr.InvalidOptions, e)
		}
	}
	firstDay, err := s.customFirstDay(o)
	if err != nil {
		return nil, importerr.Wrap(importerr.InvalidOptions, err)
	}
	result := []PlanItem{}
	seen := map[string]bool{}

	for _, id := range o.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		f := s.state.Files[id]
		if f == nil {
			return nil, importerr.New(importerr.FileUnavailable, "arquivo não encontrado")
		}
		if appdata.Contains(filepath.Join(s.input, f.Path), appdata.Root(s.input)) {
			return nil, importerr.New(importerr.InvalidPath, "pasta app reservada à aplicação")
		}
		p := PlanItem{ID: id, Source: f.Path, Action: "move"}
		if f.Status != StatusPending && f.Status != StatusError {
			p.Error = "arquivo indisponível ou em processamento"
			p.ErrorDetails = importerr.Details(importerr.New(importerr.FileUnavailable, p.Error))
		}
		if f.Conflict {
			p.Error = "câmeras divergentes na associação"
			p.ErrorDetails = importerr.Details(importerr.New(importerr.CameraConflict, p.Error))
		}
		if f.Kind == "unknown" {
			p.Action = "keep"
			p.Error = "formato desconhecido: preservado para revisão"
			p.ErrorDetails = importerr.Details(importerr.New(importerr.UnsupportedFormat, p.Error))
		}
		if f.SonyIssue != "" {
			p.Error = f.SonyIssue
		}
		date := f.Date
		if v := o.Dates[id]; v != "" {
			date = v
		}
		t, e := time.Parse("2006-01-02", date)
		if e != nil {
			return nil, importerr.New(importerr.InvalidDate, "data inválida")
		}
		if f.Kind == "trash" {
			p.Action = "delete"
		} else if f.Kind != "unknown" {
			dir := ""
			if o.Custom != nil {
				dir, e = customDest(o, f, t, firstDay)
				if e != nil {
					return nil, importerr.Wrap(importerr.InvalidOptions, e)
				}
			} else if o.Layout == "default" || o.Layout == "" {
				day := date
				if suffix := strings.TrimSpace(o.Descriptions[date]); suffix != "" {
					day += " " + suffix
				}
				dir = filepath.Join(o.Subfolder, t.Format("2006"), day)
			} else {
				day := date
				if suffix := strings.TrimSpace(o.Descriptions[date]); suffix != "" {
					day += " " + suffix
				}
				dir = filepath.Join(o.Subfolder, t.Format("2006"), day)
				camera := f.Camera
				if camera == "" {
					camera = "não identificada"
				}
				if e := component(camera); e != nil {
					return nil, importerr.Wrap(importerr.InvalidOptions, e)
				}
				if o.Layout == "camera" || o.Layout == "camera/type" || o.Layout == "type/camera" {
					dir = filepath.Join(dir, camera)
				}
			}
			name := filepath.Base(f.Path)
			if f.Kind == "proxy" {
				name = strings.TrimSuffix(name, filepath.Ext(name)) + ".mp4"
				if f.SonyOriginal != "" {
					base := filepath.Base(f.SonyOriginal)
					name = strings.TrimSuffix(base, filepath.Ext(base)) + "_proxy.mp4"
				}
			}
			p.Group = dir
			p.Destination = filepath.Join(dir, name)
		}
		result = append(result, p)
	}
	return s.adaptivePlan(result)
}
func digest(path string) (string, error) {
	return digestContext(context.Background(), path)
}
func digestContext(ctx context.Context, path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", importerr.Wrap(importerr.SourceOpen, e)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return "", importerr.Wrap(importerr.SourceStat, err)
	}
	ctx = phaseContext(ctx, "verifying", info.Size())
	h := sha256.New()
	if _, e = io.Copy(h, contextReader{ctx, f}); e != nil {
		return "", importerr.Wrap(importerr.HashRead, e)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// execute persists intent before creating a destination. Recovery only removes a
// source after both source and destination match the journaled content digest.
func (s *Service) execute(f *File) (result error) {
	if appdata.Contains(filepath.Join(s.input, f.Path), appdata.Root(s.input)) {
		return importerr.New(importerr.InvalidPath, "pasta app reservada à aplicação")
	}
	if f.LayoutGroup != "" {
		s.mu.Lock()
		seeds := s.layoutSeeds()
		s.mu.Unlock()
		if err := s.layout.Apply(f.LayoutGroup, f.LayoutProfile, seeds); err != nil {
			return err
		}
		entries, err := s.layout.Entries()
		if err != nil {
			return err
		}
		s.mu.Lock()
		for _, entry := range entries {
			if strings.HasPrefix(entry.ID, "web:") {
				if previous := s.state.Files[strings.TrimPrefix(entry.ID, "web:")]; previous != nil && previous.Status == StatusDone {
					previous.Destination = entry.Path
				}
			}
		}
		err = s.save()
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
	// Validate before registering rollback, so an old unsafe journal cannot
	// finalize or remove a file inside the inbox after a configuration change.
	if f.Destination != deleteDestination {
		if _, err := s.destinationPath(f.Destination); err != nil {
			return importerr.Wrap(importerr.InvalidPath, err)
		}
	}
	stage := "preparing"
	if f.Status == StatusMoving {
		stage = "recovering"
	}
	phaseContext(s.contextFor(f), stage, 0)
	defer func() {
		if result != nil && f.Attempt != nil {
			// Once the source is gone, a verified destination is the surviving
			// original. Finalize it instead of attempting destructive rollback.
			src, srcErr := safePath(s.input, f.Path)
			dst, dstErr := s.destinationPath(f.Destination)
			if srcErr == nil && dstErr == nil {
				if _, err := os.Stat(src); os.IsNotExist(err) {
					if sum, err := s.fileDigest(s.contextFor(f), dst); err == nil && sum == f.resultDigest() {
						f.Status, f.Error, f.Attempt = StatusDone, "", nil
						result = s.persist(f)
						return
					}
				}
			}
			result = errors.Join(result, s.rollback(f))
			result = errors.Join(result, s.persist(f))
		}
	}()

	src, e := safePath(s.input, f.Path)
	if e != nil {
		return importerr.Wrap(importerr.InvalidPath, e)
	}
	st, e := os.Stat(src)
	if os.IsNotExist(e) && f.Status == StatusMoving {
		if f.Destination == deleteDestination {
			f.Status = StatusDone
			f.Attempt = nil
			return s.persist(f)
		}
		dst, de := s.destinationPath(f.Destination)
		if de != nil {
			return importerr.Wrap(importerr.InvalidPath, de)
		}
		d, de := s.fileDigest(s.contextFor(f), dst)
		if de == nil && d == f.resultDigest() {
			f.Status = StatusDone
			f.Attempt = nil
			return s.persist(f)
		}
		return importerr.New(importerr.SourceMissing, "origem ausente; recuperação requer revisão")
	}
	if e != nil {
		return importerr.Wrap(importerr.SourceStat, e)
	}
	if st.Size() != f.Size || !st.ModTime().Equal(f.Modified) {
		return importerr.New(importerr.SourceChanged, "arquivo mudou desde a revisão")
	}
	if f.Destination == deleteDestination {
		f.Status = StatusMoving
		f.Attempt = &MoveAttempt{Files: map[string]string{}}
		if e = s.persist(f); e != nil {
			return importerr.Wrap(importerr.StatePersist, e)
		}
		phaseContext(s.contextFor(f), "finalizing", 0)
		if e = os.Remove(src); e != nil {
			return importerr.Wrap(importerr.SourceRemove, e)
		}
		f.Status = StatusDone
		f.Attempt = nil
		return s.persist(f)
	}
	dst, e := s.destinationPath(f.Destination)
	if e != nil {
		return importerr.Wrap(importerr.InvalidPath, e)
	}
	if f.Attempt != nil {
		// A transformed destination journaled before a crash can be finalized only
		// when both its identity and result digest still match our publication.
		st, statErr := os.Lstat(dst)
		sum, sumErr := s.fileDigest(s.contextFor(f), dst)
		rel, _ := filepath.Rel(s.media, dst)
		if statErr != nil || sumErr != nil || sum != f.OutputDigest || f.Attempt.Files[rel] != fsutil.Identity(st) {
			return importerr.New(importerr.Interrupted, "importação interrompida; tentativa cancelada")
		}
	}
	if err := s.contextFor(f).Err(); err != nil {
		return importerr.Wrap(importerr.CopyWrite, err)
	}
	if f.Status != StatusMoving {
		if _, e = os.Lstat(dst); !os.IsNotExist(e) {
			return importerr.New(importerr.DestinationExists, "destino já existe")
		}
		f.OutputDigest = ""
		f.Digest, e = s.fileDigest(s.contextFor(f), src)
		if e != nil {
			return importerr.Wrap(importerr.DestinationStat, e)
		}
		f.Status = StatusMoving
		f.Attempt = &MoveAttempt{Files: map[string]string{}}
		if e = s.persist(f); e != nil {
			return importerr.Wrap(importerr.StatePersist, e)
		}
	}
	if _, e = os.Stat(dst); os.IsNotExist(e) {
		if e = os.MkdirAll(filepath.Dir(dst), 0750); e != nil {
			return importerr.Wrap(importerr.DirectoryCreate, e)
		}
		if _, e = s.destinationPath(f.Destination); e != nil {
			return importerr.Wrap(importerr.InvalidPath, e)
		}
		// Hard links remain the fast path on compatible filesystems.
		if e = s.publish(src, dst, f); e != nil {
			return importerr.Wrap(importerr.InvalidPath, e)
		}
		if e = fsutil.SyncDir(filepath.Dir(dst)); e != nil {
			return importerr.Wrap(importerr.DirectorySync, e)
		}

	} else if e != nil {
		return importerr.Wrap(importerr.DirectorySync, e)
	}
	if _, err := os.Stat(src); os.IsNotExist(err) {
		sum, err := s.fileDigest(s.contextFor(f), dst)
		if err != nil || sum != f.resultDigest() {
			return importerr.New(importerr.RecoveryMismatch, "movimentação requer revisão; destino preservado")
		}
		f.Status = StatusDone
		f.Error = ""
		f.Attempt = nil
		return s.persist(f)
	}
	srcInfo, srcErr := os.Stat(src)
	dstInfo, dstErr := os.Stat(dst)
	if srcErr == nil && (srcInfo.Size() != f.Size || !srcInfo.ModTime().Equal(f.Modified)) {
		return importerr.New(importerr.SourceChanged, "origem mudou durante importação")
	}
	a, b := f.Digest, f.resultDigest()
	if srcErr != nil || dstErr != nil || !os.SameFile(srcInfo, dstInfo) {
		a, e = s.fileDigest(s.contextFor(f), src)
		if e != nil {
			return importerr.Wrap(importerr.StatePersist, e)
		}
		b, e = s.fileDigest(s.contextFor(f), dst)
		if e != nil {
			return importerr.Wrap(importerr.StatePersist, e)
		}
	}
	if a != f.Digest || b != f.resultDigest() {
		return importerr.New(importerr.ContentMismatch, "conteúdo mudou; origem preservada")
	}
	temp := filepath.Join(filepath.Dir(dst), ".takesort-"+f.ID)
	if _, statErr := os.Stat(temp); statErr == nil {
		if sum, err := s.fileDigest(s.contextFor(f), temp); err == nil && sum == f.resultDigest() {
			if err = os.Remove(temp); err != nil {
				return importerr.Wrap(importerr.TemporaryRemove, err)
			}
		}
	}
	if e = s.contextFor(f).Err(); e != nil {
		return importerr.Wrap(importerr.TemporaryRemove, e)
	}
	phaseContext(s.contextFor(f), "finalizing", 0)
	if e = os.Remove(src); e != nil {
		return importerr.Wrap(importerr.SourceRemove, e)
	}
	if e = fsutil.SyncDir(filepath.Dir(src)); e != nil {
		return importerr.Wrap(importerr.DirectorySync, e)
	}
	f.Status = StatusDone
	f.Error = ""
	f.Attempt = nil
	return s.persist(f)
}
func (s *Service) persist(f *File) (result error) {
	// Catalog verification can read large files; keep it outside the queue mutex.
	if f.Status == StatusDone && f.LayoutGroup != "" && f.Destination != deleteDestination {
		if err := s.layout.RegisterVerified(layout.Entry{ID: "web:" + f.ID, Group: f.LayoutGroup, Path: f.Destination, Kind: effectiveKind(f), Size: f.Size, Modified: f.Modified.UnixNano(), Digest: f.resultDigest()}); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer func() {
		s.mu.Unlock()
		if result == nil && f.Status == StatusDone && f.Error == "" {
			if err := s.cleanupPreviews(); err != nil {
				slog.Warn("preview cleanup", "error", err)
			}
		}
	}()
	copy := *f
	if copy.Status == StatusDone && copy.DoneAt.IsZero() {
		copy.DoneAt = s.now()
	}
	if f.Attempt != nil {
		copy.Attempt = &MoveAttempt{Files: map[string]string{}}
		for path, identity := range f.Attempt.Files {
			copy.Attempt.Files[path] = identity
		}
	}
	s.state.Files[f.ID] = &copy
	if f.Status == StatusDone {
		s.finishProgress(f)
	}
	if f.MetadataWarning != "" {
		found := false
		for _, n := range s.state.Notifications {
			if n.ID == f.ID {
				found = true
			}
		}
		if !found {
			s.state.Notifications = append(s.state.Notifications, Notification{ID: f.ID, File: f.Path, Message: f.MetadataWarning, Details: f.WarningDetails, Created: s.now()})
			if len(s.state.Notifications) > 200 {
				s.state.Notifications = s.state.Notifications[len(s.state.Notifications)-200:]
			}
		}
	}
	return s.save()
}

func (s *Service) work() error {
	if worked, err := s.dateWork(); worked {
		return err
	}
	if err := s.validateQueuedDates(); err != nil {
		return err
	}
	// The mutex also serializes manual confirmation against deadline processing.
	var next *File
	for _, f := range s.state.Files {
		if f.Kind == "trash" && f.Status == StatusQueued {
			f.Status = StatusPending
			s.state.CleanupArmed = true
			continue
		}
		if f.Status == StatusMoving {
			next = f
			break
		}
		// Deterministic order (by inbox path) instead of map iteration order.
		if f.Status == StatusQueued && (next == nil || f.Path < next.Path) {
			next = f
		}
	}
	if next != nil {
		f := next
		copy := *f
		if s.state.ImportSession == nil {
			s.enrollProgress([]string{f.ID})
			s.refreshProgress()
		}
		s.mu.Unlock()
		err := s.execute(&copy)
		s.mu.Lock()
		if e := err; e != nil {
			f = s.state.Files[copy.ID]
			f.Status = StatusError
			f.Error = e.Error()
			f.ErrorDetails = importerr.Details(e)
			s.finishProgress(f)
			if e = s.save(); e != nil {
				return importerr.Wrap(importerr.StatePersist, e)
			}
		}
		return nil
	}
	ids := []string{}
	for _, f := range s.state.Files {
		if !f.ReviewRequired && (f.MetadataEdit == nil || f.MetadataEdit.Status != EditError) && (!capturedate.Eligible(f.Path) || f.DateRead) && f.Status == StatusPending && f.Kind != "unknown" && f.Kind != "trash" && !f.Conflict && !s.now().Before(f.FirstSeen.Add(30*24*time.Hour)) {
			ids = append(ids, f.ID)
		}
	}
	if len(ids) == 0 {
		return s.finalCleanup()
	}
	plan, e := s.plan(Options{IDs: ids, Layout: "default"})
	if e != nil {
		return importerr.Wrap(importerr.StatePersist, e)
	}
	for _, p := range plan {
		f := s.state.Files[p.ID]
		if p.Error != "" {
			f.Status = StatusError
			f.Error = p.Error
			f.ErrorDetails = p.ErrorDetails
			continue
		}
		f.ConfirmedDate = f.Date
		f.LayoutGroup = p.Group
		f.LayoutProfile = p.Profile
		f.Destination = p.Destination
		if p.Action == "delete" {
			f.Destination = deleteDestination
		}
		f.Status = StatusQueued
	}
	queued := []string{}
	for _, p := range plan {
		if s.state.Files[p.ID].Status == StatusQueued {
			queued = append(queued, p.ID)
		}
	}
	s.state.CleanupArmed = true
	s.enrollProgress(queued)
	return s.save()
}
func (s *Service) Run(ctx context.Context) {
	s.ctx = ctx
	var workers sync.WaitGroup
	workers.Add(3)
	go func() { defer workers.Done(); s.previewWorker(ctx) }()
	go func() { defer workers.Done(); s.previewWorker(ctx) }()
	go func() { defer workers.Done(); s.metadataWorker(ctx) }()
	defer workers.Wait()
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		var e error
		if !s.hasQueuedWork() {
			e = s.scan()
		}
		if e == nil {
			e = s.work()
		}
		backlog := s.hasQueuedWork()
		s.mu.Unlock()
		if e == nil && backlog {
			continue
		}
		if e != nil {
			slog.Error("review queue", "error", fmt.Sprint(e))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) fileDigest(ctx context.Context, path string) (string, error) {
	if s.hashFile != nil {
		return s.hashFile(ctx, path)
	}
	return digestContext(ctx, path)
}

// Caller holds the queue lock. Drain ready work without a scan/debounce delay per file.
func (s *Service) hasQueuedWork() bool {
	for _, f := range s.state.Files {
		if f.Status == StatusQueued || f.Status == StatusMoving || f.MetadataEdit != nil && (f.MetadataEdit.Status == EditQueued || f.MetadataEdit.Status == EditWriting) {
			return true
		}
	}
	return false
}
