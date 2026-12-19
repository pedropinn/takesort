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

func editableJPEG(t *testing.T, s *Service) *File {
	t.Helper()
	path := filepath.Join(s.input, "DSC.JPG")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = jpeg.Encode(out, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil)
	if ce := out.Close(); err == nil {
		err = ce
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = s.scan(); err != nil {
		t.Fatal(err)
	}
	for _, f := range s.state.Files {
		if f.Path == "DSC.JPG" {
			return f
		}
	}
	t.Fatal("missing JPEG")
	return nil
}
func TestDateQueueEditsBeforeImport(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("ExifTool required")
	}
	s := service(t)
	f := editableJPEG(t, s)
	original, _ := os.Stat(filepath.Join(s.input, f.Path))
	s.enqueueDate(f, "2025-02-03")
	s.enqueueDate(f, "2025-04-05")
	plan, err := s.plan(Options{IDs: []string{f.ID}})
	if err != nil {
		t.Fatal(err)
	}
	f.LayoutGroup, f.LayoutProfile, f.Destination, f.Status = plan[0].Group, plan[0].Profile, plan[0].Destination, "queued"
	runWork(t, s)
	if f.Status != "queued" || f.MetadataEdit.Status != "done" {
		t.Fatal(f)
	}
	stamp, _, err := capturedate.Read(context.Background(), filepath.Join(s.input, f.Path))
	if err != nil || stamp.Format("2006-01-02") != "2025-04-05" {
		t.Fatal(stamp, err)
	}
	info, err := os.Stat(filepath.Join(s.input, f.Path))
	if err != nil || !info.ModTime().Equal(original.ModTime()) {
		t.Fatal(info, err)
	}
	runWork(t, s)
	if s.state.Files[f.ID].Status != "done" {
		t.Fatal(s.state.Files[f.ID])
	}
}
func TestDateEditFailureIsSeparateAndDoesNotBlockOtherFiles(t *testing.T) {
	s := service(t)
	bad := add(t, s, "broken.JPG")
	ok := add(t, s, "sound.WAV")
	original, _ := os.ReadFile(filepath.Join(s.input, bad.Path))
	s.enqueueDate(bad, "2025-02-03")
	for _, f := range []*File{bad, ok} {
		f.Status = "queued"
		f.Destination = f.ID + filepath.Ext(f.Path)
	}
	runWork(t, s)
	if bad.MetadataEdit.Status != "error" || bad.Error != "" {
		t.Fatal(bad)
	}
	after, _ := os.ReadFile(filepath.Join(s.input, bad.Path))
	if string(after) != string(original) {
		t.Fatal("original changed")
	}
	runWork(t, s)
	if s.state.Files[ok.ID].Status != "done" || bad.Status != "pending" {
		t.Fatal(bad, s.state.Files[ok.ID])
	}
}
func TestUnchangedDateDoesNotEnqueue(t *testing.T) {
	s := service(t)
	f := add(t, s, "p.JPG")
	s.enqueueDate(f, f.Date)
	if f.MetadataEdit != nil {
		t.Fatal("unnecessary edit")
	}
}
func TestDateEditRecoveryAfterReplacement(t *testing.T) {
	if _, err := exec.LookPath("exiftool"); err != nil {
		t.Skip("ExifTool required")
	}
	s := service(t)
	f := editableJPEG(t, s)
	s.enqueueDate(f, "2024-02-03")
	a := &DateEditAttempt{Version: f.MetadataEdit.Version, Target: f.MetadataEdit.Target, Temp: ".takesort-edit-recovery.JPG"}
	f.MetadataEdit.Status = "writing"
	f.MetadataEdit.Attempt = a
	copy := *a
	if _, err := s.performDateEdit(context.Background(), *f, &copy); err != nil {
		t.Fatal(err)
	}
	// The durable ready journal survives a crash before completion is saved.
	loaded, err := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	runWork(t, loaded)
	if loaded.state.Files[f.ID].MetadataEdit.Status != "done" {
		t.Fatal(loaded.state.Files[f.ID])
	}
}
func TestUneditedImportUsesOneHashAndOneLink(t *testing.T) {
	s := service(t)
	f := add(t, s, "clip.mp4")
	f.DateSource = "filename"
	reads, links := 0, 0
	s.hashFile = func(ctx context.Context, path string) (string, error) { reads++; return digestContext(ctx, path) }
	s.link = func(src, dst string) error { links++; return os.Link(src, dst) }
	before, _ := os.Stat(filepath.Join(s.input, f.Path))
	plan, err := s.plan(Options{IDs: []string{f.ID}})
	if err != nil {
		t.Fatal(err)
	}
	f.LayoutGroup, f.LayoutProfile, f.Destination, f.Status = plan[0].Group, plan[0].Profile, plan[0].Destination, "queued"
	runWork(t, s)
	after, err := os.Stat(filepath.Join(s.media, f.Destination))
	if err != nil {
		t.Fatal(err)
	}
	if reads != 1 || links != 1 || !os.SameFile(before, after) {
		t.Fatal(reads, links)
	}
	t.Logf("hardlink import: %d full read, %d link, zero copies", reads, links)
}

func TestDateQueueLatestEditWhileWriting(t *testing.T) {
	s := service(t)
	f := add(t, s, "p.JPG")
	started, release := make(chan bool), make(chan bool)
	calls := 0
	s.writeDate = func(ctx context.Context, src, dst string, stamp time.Time) error {
		calls++
		if calls == 1 {
			started <- true
			<-release
		}
		return os.WriteFile(dst, []byte(stamp.Format("2006-01-02")), 0640)
	}
	s.enqueueDate(f, "2024-01-01")
	done := make(chan bool)
	go func() {
		s.mu.Lock()
		_, err := s.dateWork()
		s.mu.Unlock()
		if err != nil {
			t.Error(err)
		}
		done <- true
	}()
	<-started
	s.mu.Lock()
	s.enqueueDate(f, "2025-02-03")
	s.mu.Unlock()
	release <- true
	<-done
	if f.MetadataEdit.Status != "queued" {
		t.Fatal(f.MetadataEdit)
	}
	runWork(t, s)
	data, err := os.ReadFile(filepath.Join(s.input, f.Path))
	if err != nil || string(data) != "2025-02-03" || f.MetadataEdit.Status != "done" {
		t.Fatal(string(data), err, f.MetadataEdit)
	}
}
func TestDateQueueCancelBeforeWrite(t *testing.T) {
	s := service(t)
	f := add(t, s, "p.JPG")
	baseline := f.Date
	s.enqueueDate(f, "2024-01-01")
	s.enqueueDate(f, baseline)
	if f.MetadataEdit.Status != "done" {
		t.Fatal(f.MetadataEdit)
	}
}

func TestFailedDateEditRequiresReviewOnlyForChangedGroup(t *testing.T) {
	s := service(t)
	bad := add(t, s, "bad.JPG")
	video := add(t, s, "v.MP4")
	audio := add(t, s, "s.WAV")
	s.enqueueDate(bad, "2025-02-03")
	video.Date = "2025-02-03"
	video.DateSource = dateManual
	plan, err := s.plan(Options{IDs: []string{bad.ID, video.ID, audio.ID}})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range plan {
		f := s.state.Files[item.ID]
		f.LayoutGroup, f.LayoutProfile, f.Destination, f.Status = item.Group, item.Profile, item.Destination, "queued"
		f.ConfirmedMoves = item.LayoutRevision
	}
	runWork(t, s)
	runWork(t, s)
	if !video.ReviewRequired || video.Status != "pending" || video.Error == "" || s.state.Files[audio.ID].Status != "done" {
		t.Fatal(video, s.state.Files[audio.ID])
	}
	if _, err = os.Stat(filepath.Join(s.input, video.Path)); err != nil {
		t.Fatal(err)
	}
}

func TestReviewRequiredIsNotImportedByDeadline(t *testing.T) {
	s := service(t)
	f := add(t, s, "v.mp4")
	f.FirstSeen = s.now().Add(-31 * 24 * time.Hour)
	f.DateRead = true
	f.ReviewRequired = true
	runWork(t, s)
	if f.Status != "pending" {
		t.Fatal("deadline bypassed required review", f)
	}
}
