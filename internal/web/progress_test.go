package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func view(s *Service) ImportProgress { return s.snapshotProgress() }

func TestProgressSessionAccounting(t *testing.T) {
	s := service(t)
	a := add(t, s, "a.wav")
	b := add(t, s, "b.wav")
	trash := add(t, s, "c.thm")
	a.Status = "queued"
	b.Status = "queued"
	trash.Status = "queued"
	trash.Destination = "DELETE"
	s.enrollProgress([]string{a.ID, trash.ID})
	s.enrollProgress([]string{a.ID, b.ID})
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	initial := view(s)
	if initial.Total.Count != 2 || initial.Discards.Count != 1 || initial.Remaining.Bytes != a.Size+b.Size {
		t.Fatal(initial)
	}
	ctx := phaseContext(s.contextFor(a), "copying", a.Size)
	advanceProgress(ctx, 5)
	halfway := view(s)
	if halfway.Current.Bytes != 5 || halfway.Done.Bytes != 0 {
		t.Fatal(halfway)
	}
	ctx = phaseContext(ctx, "verifying", a.Size)
	advanceProgress(ctx, 5)
	if view(s).Current.Bytes != 5 {
		t.Fatal("multiple passes counted together")
	}
	a.Status = "done"
	s.finishProgress(a)
	b.Status = "error"
	s.finishProgress(b)
	trash.Status = "done"
	s.finishProgress(trash)
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	final := view(s)
	if final.Active || final.Done.Count != 1 || final.Failed.Count != 1 || final.Discarded.Count != 1 || final.Total.Bytes != a.Size+b.Size {
		t.Fatal(final)
	}
	b.Status = "pending"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if view(s).Failed.Count != 1 {
		t.Fatal("later edits erased attempt result")
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil {
		t.Fatal(e)
	}
	if view(reopened).Done.Bytes != a.Size {
		t.Fatal(view(reopened))
	}
	a.Status = "queued"
	s.enrollProgress([]string{a.ID})
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if p := view(s); p.ID == initial.ID || p.Total.Count != 1 {
		t.Fatal(p)
	}
}
func TestProgressEndpointAndDismiss(t *testing.T) {
	s := service(t)
	a := add(t, s, "a.wav")
	a.Status = "queued"
	s.enrollProgress([]string{a.ID})
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	s.mu.Lock()
	ready := make(chan ImportProgress, 1)
	go func() {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/import-progress", nil))
		var p ImportProgress
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Error(err)
		}
		ready <- p
	}()
	select {
	case p := <-ready:
		if !p.Active {
			t.Error(p)
		}
	case <-time.After(time.Second):
		t.Error("progress blocked on queue lock")
	}
	s.mu.Unlock()
	dismiss := func() int {
		r := httptest.NewRequest("POST", "/api/import-progress/dismiss", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	if dismiss() != 409 {
		t.Fatal("dismissed active import")
	}
	a.Status = "done"
	s.finishProgress(a)
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if dismiss() != 200 || view(s).Visible {
		t.Fatal("cannot dismiss result")
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil || view(reopened).Visible {
		t.Fatal("dismissal not persisted", e)
	}
}
func TestProgressMigrationAndRecovery(t *testing.T) {
	s := service(t)
	a := add(t, s, "a.wav")
	b := add(t, s, "b.wav")
	old := add(t, s, "old.wav")
	a.Status = "queued"
	b.Status = "moving"
	old.Status = "done"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil {
		t.Fatal(e)
	}
	p := view(reopened)
	if p.Total.Count != 2 || p.Current.Stage != "recovering" || p.Current.Bytes != 0 {
		t.Fatal(p)
	}
	// Ordinary copies and checks retain their cancellation semantics.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := (contextReader{ctx, strings.NewReader("data")}).Read(make([]byte, 4)); e == nil {
		t.Fatal("cancel ignored")
	}
}
func TestProgressRealImport(t *testing.T) {
	s := service(t)
	a := add(t, s, "a.wav")
	a.Status = "queued"
	a.Destination = "out.wav"
	s.enrollProgress([]string{a.ID})
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	runWork(t, s)
	p := view(s)
	if p.Active || p.Done.Count != 1 || p.Done.Bytes != a.Size || p.Current.ID != "" {
		t.Fatal(p)
	}
}

type gatedProgressReader struct {
	first   bool
	release <-chan struct{}
}

func (r *gatedProgressReader) Read(p []byte) (int, error) {
	if !r.first {
		r.first = true
		copy(p, "data")
		return 4, nil
	}
	<-r.release
	return 0, io.EOF
}
func TestProgressDuringSlowRead(t *testing.T) {
	s := service(t)
	f := add(t, s, "large.wav")
	f.Status = "queued"
	s.enrollProgress([]string{f.ID})
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	ctx := phaseContext(s.contextFor(f), "copying", f.Size)
	release := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		if _, err := io.Copy(io.Discard, contextReader{ctx, &gatedProgressReader{release: release}}); err != nil {
			t.Error(err)
		}
		close(finished)
	}()
	deadline := time.After(time.Second)
	for view(s).Current.Bytes != 4 {
		select {
		case <-deadline:
			close(release)
			t.Fatal("live progress unavailable before completion")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	p := view(s)
	if p.Done.Bytes != 0 || !p.Active {
		t.Error(p)
	}
	// Transient counters must not survive a restart as completed work.
	reopened, err := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if err != nil {
		t.Error(err)
	} else if p := view(reopened); p.Current.Bytes != 0 || p.Done.Bytes != 0 {
		t.Error(p)
	}
	close(release)
	<-finished
}
