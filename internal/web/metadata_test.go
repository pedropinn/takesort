package web

import (
	"context"
	"github.com/pinn/takesort/internal/capturedate"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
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
	if done.Status != "done" || done.OutputDigest != "" {
		t.Fatalf("%+v", done)
	}
	got, _, e := capturedate.Read(context.Background(), filepath.Join(s.media, "out.jpg"))
	if e != nil || !got.IsZero() {
		t.Fatal(got, e)
	}
	if _, e = os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("source not removed")
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil || reopened.state.Files[f.ID].Status != "done" {
		t.Fatal(e)
	}
}
func TestImportDoesNotWriteMetadataWarnings(t *testing.T) {
	s := service(t)
	f := add(t, s, "CAM_20261119105342_0077_D.JPG")
	f.Status = "queued"
	f.Destination = "out.jpg"
	runWork(t, s)
	if s.state.Files[f.ID].Status != "done" || len(s.state.Notifications) != 0 {
		t.Fatal(s.state)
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
	f.DateSource = dateManual
	f.CaptureTime = capturedate.Manual("2025-02-03", time.Time{}, f.Path)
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
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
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
