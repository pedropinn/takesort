package web

import (
	"context"
	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/fsutil"
	"github.com/pinn/takesort/internal/importerr"
	"github.com/pinn/takesort/internal/layout"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type DateEdit struct {
	Applied  string             `json:"applied"`
	Version  uint64             `json:"version"`
	Target   time.Time          `json:"target"`
	Status   EditStatus         `json:"status"`
	Sequence uint64             `json:"sequence"`
	Errors   []importerr.Detail `json:"errors,omitempty"`
	Attempt  *DateEditAttempt   `json:"attempt,omitempty"`
}
type DateEditAttempt struct {
	Version                                                    uint64
	Target                                                     time.Time
	Temp                                                       string
	SourceIdentity, SourceDigest, OutputIdentity, OutputDigest string
	Ready                                                      bool
}

func (s *Service) enqueueDate(f *File, day string) {
	if !capturedate.Writable(f.Path) {
		return
	}
	if day == f.Date && (f.MetadataEdit == nil || f.MetadataEdit.Status != EditError) {
		return
	}
	previous := f.CaptureTime
	if previous.IsZero() {
		previous = f.Modified.In(capturedate.Location())
	}
	edit := DateEdit{Applied: f.Date}
	if f.MetadataEdit != nil {
		edit = *f.MetadataEdit
	}
	if edit.Status == EditError {
		edit.Attempt = nil
	}
	edit.Version++
	edit.Target = capturedate.Manual(day, previous, f.Path)
	edit.Status = EditQueued
	if edit.Attempt == nil && edit.Applied == day {
		edit.Status = EditDone
	}
	s.state.DateEditSequence++
	edit.Sequence = s.state.DateEditSequence
	edit.Errors = nil
	f.MetadataEdit = &edit
	f.Date = day
	f.DateSource = dateManual
	f.CaptureTime = edit.Target
}

// dateWork runs on the same scheduler as moves, with disk I/O outside the queue lock.
func (s *Service) dateWork() (bool, error) {
	files := []*File{}
	for _, f := range s.state.Files {
		if f.MetadataEdit != nil && (f.MetadataEdit.Status == EditQueued || f.MetadataEdit.Status == EditWriting) {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return false, nil
	}
	sort.Slice(files, func(i, j int) bool { return files[i].MetadataEdit.Sequence < files[j].MetadataEdit.Sequence })
	f := files[0]
	edit := *f.MetadataEdit
	if edit.Attempt == nil {
		edit.Attempt = &DateEditAttempt{Version: edit.Version, Target: edit.Target, Temp: filepath.Join(filepath.Dir(f.Path), ".takesort-edit-"+newID()+filepath.Ext(f.Path))}
	}
	edit.Status = EditWriting
	f.MetadataEdit = &edit
	if err := s.save(); err != nil {
		return true, err
	}
	file := *f
	attempt := *edit.Attempt
	s.mu.Unlock()
	info, err := s.performDateEdit(s.moveContext(), file, &attempt)
	s.mu.Lock()
	f = s.state.Files[file.ID]
	current := *f.MetadataEdit
	if err != nil {
		current.Status = EditError
		current.Errors = importerr.Details(importerr.Wrap(importerr.DateEditFailed, err))
		if current.Version != attempt.Version {
			current.Status = EditQueued
			if !attempt.Ready {
				current.Attempt = nil
			}
		}
		s.state.Notifications = append(s.state.Notifications, Notification{ID: newID(), File: f.Path, Message: "Falha ao alterar data: " + err.Error(), Details: current.Errors, Created: s.now()})
	} else {
		f.Size = info.Size()
		f.Modified = info.ModTime()
		f.Digest = ""
		f.OutputDigest = ""
		f.MetadataVersion++
		f.DateRead = true
		f.MetadataRead = true
		f.MetadataErrors = nil
		f.MetadataNext = time.Time{}
		current.Errors = nil
		s.observations[f.Path] = observation{Size: f.Size, Modified: f.Modified, Count: s.checks}
		if session := s.state.ImportSession; session != nil {
			if entry, ok := session.Entries[f.ID]; ok {
				entry.Size = f.Size
				session.Entries[f.ID] = entry
			}
		}
		current.Applied = attempt.Target.Format("2006-01-02")
		current.Attempt = nil
		current.Status = EditDone
		if current.Version != attempt.Version {
			current.Status = EditQueued
		}
	}
	if len(s.state.Notifications) > 200 {
		s.state.Notifications = s.state.Notifications[len(s.state.Notifications)-200:]
	}
	f.MetadataEdit = &current
	return true, s.save()
}
func (s *Service) performDateEdit(ctx context.Context, f File, a *DateEditAttempt) (os.FileInfo, error) {
	src, err := safePath(s.input, f.Path)
	if err != nil {
		return nil, err
	}
	temp, err := safePath(s.input, a.Temp)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(src)
	if err != nil {
		return nil, err
	}
	if a.Ready && fsutil.Identity(info) == a.OutputIdentity {
		sum, err := digest(src)
		if err != nil || sum != a.OutputDigest {
			return nil, importerr.New(importerr.DateEditRecovery, "resultado da edição diverge")
		}
		return info, fsutil.SyncDir(filepath.Dir(src))
	}
	if !a.Ready {
		if info.Size() != f.Size || !info.ModTime().Equal(f.Modified) {
			return nil, importerr.New(importerr.DateEditChanged, "arquivo mudou antes da edição")
		}
		if _, err = os.Lstat(temp); !os.IsNotExist(err) {
			return nil, importerr.New(importerr.DateEditRecovery, "temporário preservado para revisão: "+temp)
		}
		a.SourceIdentity = fsutil.Identity(info)
		a.SourceDigest, err = digest(src)
		if err != nil {
			return nil, err
		}
		write := capturedate.WriteTo
		if s.writeDate != nil {
			write = s.writeDate
		}
		if err = write(ctx, src, temp, a.Target); err != nil {
			return nil, err
		}
		if err = os.Chtimes(temp, f.Modified, f.Modified); err != nil {
			return nil, err
		}
		out, err := os.Open(temp)
		if err != nil {
			return nil, err
		}
		err = out.Sync()
		closeErr := out.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		output, err := os.Stat(temp)
		if err != nil {
			return nil, err
		}
		a.OutputIdentity = fsutil.Identity(output)
		a.OutputDigest, err = digest(temp)
		if err != nil {
			return nil, err
		}
		a.Ready = true
		s.mu.Lock()
		copy := *s.state.Files[f.ID].MetadataEdit
		copy.Attempt = a
		s.state.Files[f.ID].MetadataEdit = &copy
		err = s.save()
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
	original, err := os.Stat(src)
	if err != nil {
		return nil, err
	}
	sum, err := digest(src)
	if err != nil || fsutil.Identity(original) != a.SourceIdentity || sum != a.SourceDigest {
		return nil, importerr.New(importerr.DateEditChanged, "origem mudou; resultado temporário preservado: "+temp)
	}
	output, err := os.Stat(temp)
	if err != nil {
		return nil, err
	}
	sum, err = digest(temp)
	if err != nil || fsutil.Identity(output) != a.OutputIdentity || sum != a.OutputDigest {
		return nil, importerr.New(importerr.DateEditRecovery, "temporário divergente")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if _, err = safePath(s.input, f.Path); err != nil {
		return nil, err
	}
	if err = os.Rename(temp, src); err != nil {
		return nil, err
	}
	if err = fsutil.SyncDir(filepath.Dir(src)); err != nil {
		return nil, err
	}
	return os.Stat(src)
}

// Failed edits never count as failed media moves. Recheck group layouts before
// publishing any queued file; changed destinations require another review.
func (s *Service) validateQueuedDates() error {
	profiles := map[string]layout.Profile{}
	stale := map[string]bool{}
	for _, f := range s.state.Files {
		if f.Status == StatusQueued && f.ConfirmedDate != "" && f.ConfirmedDate != f.Date {
			stale[f.LayoutGroup] = true
		}
	}
	for _, f := range s.state.Files {
		if f.Status != StatusQueued {
			continue
		}
		if f.MetadataEdit != nil && f.MetadataEdit.Status == EditError {
			f.Status = StatusPending
			if session := s.state.ImportSession; session != nil {
				delete(session.Entries, f.ID)
			}
			continue
		}
		if f.LayoutGroup != "" {
			p := profiles[f.LayoutGroup]
			p.Include(effectiveKind(f))
			profiles[f.LayoutGroup] = p
		}
	}
	for group, p := range profiles {
		resolved, moves, err := s.layout.Preview(group, p, s.layoutSeeds())
		for _, f := range s.state.Files {
			if f.Status != StatusQueued || f.LayoutGroup != group {
				continue
			}
			expected := filepath.Join(group, resolved.Folder(effectiveKind(f)), filepath.Base(f.Destination))
			if stale[group] || err != nil || expected != f.Destination || f.ConfirmedMoves != "" && layout.Revision(moves) != f.ConfirmedMoves {
				f.Status = StatusPending
				f.Error = "Destinos alterados após editar datas; revise novamente."
				f.ReviewRequired = true
				f.ErrorDetails = importerr.Details(importerr.New(importerr.ImportReview, f.Error))
				if session := s.state.ImportSession; session != nil {
					delete(session.Entries, f.ID)
				}
			}
			f.ConfirmedMoves = ""
		}
	}
	return s.save()
}
