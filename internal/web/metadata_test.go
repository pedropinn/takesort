package web

import (
	"context"
	"github.com/pinn/takesort/internal/capturedate"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTransformedImportAndRestart(t *testing.T) {
	if _, e := exec.LookPath("exiftool"); e != nil {
		t.Skip("ExifTool required")
	}
	s := service(t)
	path := filepath.Join(s.input, "CAM_20261119105342_0077_D.JPG")
	img, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	if err := jpeg.Encode(img, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	if err := img.Close(); err != nil {
		t.Fatal(err)
	}
	if e = s.scan(); e != nil {
		t.Fatal(e)
	}
	var f *File
	for _, entry := range s.state.Files {
		f = entry
	}
	f.Destination = "out.jpg"
	f.Status = "queued"
	runWork(t, s)
	done := s.state.Files[f.ID]
	if done.Status != "done" || done.Digest == done.OutputDigest || done.OutputDigest == "" {
		t.Fatalf("%+v", done)
	}
	got, _, e := capturedate.Read(context.Background(), filepath.Join(s.media, "out.jpg"))
	if e != nil || got.Format("2006-01-02 15:04:05") != "2026-11-19 10:53:42" {
		t.Fatal(got, e)
	}
	if _, e = os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("source not removed")
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1)
	if e != nil || reopened.state.Files[f.ID].Status != "done" {
		t.Fatal(e)
	}
}
func TestMetadataWarningNotifications(t *testing.T) {
	s := service(t)
	f := add(t, s, "CAM_20261119105342_0077_D.JPG")
	f.Status = "queued"
	f.Destination = "out.jpg"
	runWork(t, s)
	if s.state.Files[f.ID].Status != "done" || len(s.state.Notifications) != 1 {
		t.Fatal(s.state)
	}
	req := httptest.NewRequest("POST", "/api/notifications/read", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1)
	if e != nil || !reopened.state.Notifications[0].Read {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(filepath.Join(s.media, "out.jpg")); e != nil || string(b) != "original media content" {
		t.Fatal(string(b), e)
	}
}

func TestTransformedRecovery(t *testing.T) {
	if _, e := exec.LookPath("exiftool"); e != nil {
		t.Skip("ExifTool required")
	}
	s := service(t)
	src := filepath.Join(s.input, "CAM_20261119105342_0077_D.JPG")
	img, _ := os.Create(src)
	if err := jpeg.Encode(img, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	if err := img.Close(); err != nil {
		t.Fatal(err)
	}
	if e := s.scan(); e != nil {
		t.Fatal(e)
	}
	var f *File
	for _, entry := range s.state.Files {
		f = entry
	}
	f.Destination = "out.jpg"
	f.Status = "moving"
	f.Digest, _ = digest(src)
	f.Attempt = &MoveAttempt{Files: map[string]string{}}
	if e := s.persist(f); e != nil {
		t.Fatal(e)
	}
	dst := filepath.Join(s.media, f.Destination)
	if e := s.publishWithDate(src, dst, f); e != nil {
		t.Fatal(e)
	}
	// Simulate a restart after publication and before removal of the original.
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1)
	if e != nil {
		t.Fatal(e)
	}
	runWork(t, reopened)
	if reopened.state.Files[f.ID].Status != "done" {
		t.Fatal(reopened.state.Files[f.ID])
	}
	if _, e = os.Stat(src); !os.IsNotExist(e) {
		t.Fatal("source retained")
	}
}
