package web

import (
	"context"
	"github.com/pinn/takesort/internal/capturedate"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSlowMetadataDoesNotBlockFilesAfterReload(t *testing.T) {
	s := service(t)
	f := add(t, s, "photo.ARW")
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	release := filepath.Join(bin, "release")
	script := "#!/bin/sh\ntouch '" + started + "'\nwhile [ ! -f '" + release + "' ]; do sleep 0.01; done\nprintf '%s' '[{\"Model\":\"Camera\"}]'\n"
	if err := os.WriteFile(filepath.Join(bin, "exiftool"), []byte(script), 0750); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	done := make(chan struct{})
	go func() { s.metadataOne(context.Background()); close(done) }()
	defer func() {
		if err := os.WriteFile(release, nil, 0600); err != nil {
			t.Error(err)
		}
		<-done
	}()
	deadline := time.Now().Add(time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("metadata did not start")
		}
		time.Sleep(time.Millisecond)
	}
	handler := s.Handler()
	response := make(chan int, 1)
	go func() {
		for i := 0; i < 10; i++ {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/files", nil))
			if w.Code != 200 {
				response <- w.Code
				return
			}
		}
		response <- 200
	}()
	select {
	case code := <-response:
		if code != 200 {
			t.Fatal(code)
		}
	case <-time.After(time.Second):
		t.Fatal("reloads blocked by ExifTool")
	}
	s.mu.Lock()
	f.Date = "2025-02-03"
	f.DateSource = dateManual
	s.mu.Unlock()
}

func TestPrepareDatesDoesNotBlockQueueAndHonorsMetadata(t *testing.T) {
	s := service(t)
	f := add(t, s, "CAM_20261119105342_0077_D.JPG")
	bin := t.TempDir()
	script := "#!/bin/sh\nprintf '%s' '[{\"ExifIFD:DateTimeOriginal\":\"2024:02:03 12:34:56\",\"File:FileType\":\"JPEG\"}]'\n"
	if err := os.WriteFile(filepath.Join(bin, "exiftool"), []byte(script), 0750); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := s.prepareDates(context.Background(), []string{f.ID}); err != nil {
		t.Fatal(err)
	}
	if f.Date != f.Modified.In(capturedate.Location()).Format("2006-01-02") || f.DateSource != "modtime" || !f.DateRead {
		t.Fatal(f)
	}
}
