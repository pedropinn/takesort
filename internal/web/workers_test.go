package web

import (
	"context"
	"github.com/pinn/takesort/internal/importerr"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func waitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}
func fakeTool(t *testing.T, bin, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0750); err != nil {
		t.Fatal(err)
	}
}
func TestMetadataChronologicalOrderAndDaySummary(t *testing.T) {
	s := service(t)
	late := add(t, s, "a.JPG")
	late.Date = "2025-01-02"
	first := add(t, s, "b.JPG")
	first.Date = "2024-01-01"
	second := add(t, s, "c.JPG")
	late.Date = "2025-01-02"
	first.Date = "2024-01-01"
	second.Date = first.Date
	bin := t.TempDir()
	fakeTool(t, bin, "exiftool", `printf '%s' '[{"Model":"Camera"}]'`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	s.metadataOne(context.Background())
	if !first.MetadataRead || second.MetadataRead || late.MetadataRead {
		t.Fatal("metadata not ordered by date/path")
	}
	// Completion moves to the resolved day, including retained failures.
	first.Date = "2025-01-02"
	second.MetadataRead = true
	second.DateRead = true
	second.MetadataErrors = importerr.Details(importerr.New(importerr.MetadataRead, "test"))
	s.refreshProgress()
	days := s.snapshotProgress().Metadata.Days
	if len(days) != 2 || days[0].Date != "2024-01-01" || days[0].Failed != 1 || days[0].Active || days[1].Done != 1 || days[1].Total != 2 || !days[1].Active {
		t.Fatal(days)
	}
}
func TestWorkersParallelPreviewDedupAndCancellation(t *testing.T) {
	s := service(t)
	f := add(t, s, "photo.JPG")
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	calls := filepath.Join(bin, "calls")
	release := filepath.Join(bin, "release")
	fakeTool(t, bin, "ffmpeg", `for arg; do out="$arg"; done
printf x >> '`+calls+`'
touch '`+started+`'
while [ ! -f '`+release+`' ]; do sleep 0.01; done
printf jpeg > "$out"
`)
	fakeTool(t, bin, "exiftool", `printf '%s' '[{"Model":"Camera"}]'`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(context.Background())
	previewDone := make(chan struct{})
	metadataDone := make(chan struct{})
	go func() { s.previewWorker(ctx); close(previewDone) }()
	go func() { s.metadataWorker(ctx); close(metadataDone) }()
	defer func() {
		cancel()
		if err := os.WriteFile(release, nil, 0600); err != nil {
			t.Error(err)
		}
		<-previewDone
		<-metadataDone
	}()
	waitFile(t, started)
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mu.Lock()
		complete := f.MetadataRead
		copy := *f
		s.mu.Unlock()
		if complete {
			requestCtx, stop := context.WithCancel(context.Background())
			stop()
			if _, _, err := s.ensurePreview(requestCtx, copy, false); err == nil {
				t.Fatal("cancelled request waited")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("preview blocked metadata")
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.mu.Lock()
	copy := *f
	s.mu.Unlock()
	result := make(chan error, 1)
	go func() { _, _, err := s.ensurePreview(context.Background(), copy, false); result <- err }()
	if err := os.WriteFile(release, nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP did not reuse prewarm")
	}
	data, _ := os.ReadFile(calls)
	if string(data) != "x" {
		t.Fatal("duplicate generation", string(data))
	}
}
func TestBackgroundYieldsToImportAndVisibleRequest(t *testing.T) {
	s := service(t)
	f := add(t, s, "photo.JPG")
	other := add(t, s, "other.JPG")
	other.Status = "queued"
	if _, processed, _ := s.ensurePreview(context.Background(), *f, true); processed {
		t.Fatal("prewarm ran during import")
	}
	other.Status = "pending"
	s.previewWaiters.Add(1)
	if _, processed, _ := s.ensurePreview(context.Background(), *f, true); processed {
		t.Fatal("prewarm ignored visible request")
	}
	s.previewWaiters.Add(-1)
}
func TestPrewarmBudgetDoesNotChurn(t *testing.T) {
	s := service(t)
	s.previewLimit = 4
	add(t, s, "a.JPG")
	add(t, s, "b.JPG")
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	fakeTool(t, bin, "ffmpeg", `for arg; do out="$arg"; done
printf x >> '`+calls+`'
printf jpeg > "$out"
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.previewWorker(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	waitFile(t, calls)
	time.Sleep(1200 * time.Millisecond)
	data, _ := os.ReadFile(calls)
	if string(data) != "x" {
		t.Fatal("budget churn", string(data))
	}
}

func TestPrewarmCancellationDoesNotPoisonCache(t *testing.T) {
	s := service(t)
	f := add(t, s, "photo.JPG")
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	fakeTool(t, bin, "ffmpeg", `touch '`+started+`'
exec sleep 30
`)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.previewWorker(ctx); close(done) }()
	defer cancel()
	waitFile(t, started)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("preview worker did not stop")
	}
	if _, err := os.Stat(filepath.Join(s.data, "previews", previewKey(f)+".missing")); !os.IsNotExist(err) {
		t.Fatal("cancellation cached as unavailable", err)
	}
}
