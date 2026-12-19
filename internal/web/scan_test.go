package web

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pinn/takesort/internal/importerr"
)

func TestScanForgetsRemovedFolderAndLegacyMissingFiles(t *testing.T) {
	s := service(t)
	keep := add(t, s, "keep.wav")
	add(t, s, "card/a.wav")
	legacy := add(t, s, "card/sub/b.wav")
	legacy.Status = "missing"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	before := view(s).Revision
	if err := os.RemoveAll(filepath.Join(s.input, "card")); err != nil {
		t.Fatal(err)
	}
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Files) != 1 || s.state.Files[keep.ID] != keep {
		t.Fatal(s.state.Files)
	}
	if p := view(s); p.Revision <= before || len(p.Metadata.Days) != 1 || p.Metadata.Days[0].Total != 1 {
		t.Fatal(p)
	}
	reopened, err := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.state.Files) != 1 || reopened.state.Files[keep.ID] == nil {
		t.Fatal(reopened.state.Files)
	}
}

func TestRemovedFileMustStabilizeAgain(t *testing.T) {
	s := service(t)
	old := add(t, s, "clip.wav")
	old.Manual = "Camera"
	path := filepath.Join(s.input, old.Path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Files) != 0 || len(view(s).Metadata.Days) != 0 {
		t.Fatal("removed file still visible")
	}
	s.checks = 2
	if err := os.WriteFile(path, []byte("original media content"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, old.Modified, old.Modified); err != nil {
		t.Fatal(err)
	}
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Files) != 0 {
		t.Fatal("reused observations from the removed file")
	}
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Files) != 1 {
		t.Fatal(s.state.Files)
	}
	for _, f := range s.state.Files {
		if f.ID == old.ID || f.Manual != "" || f.Status != "pending" {
			t.Fatal(f)
		}
	}
}

func TestScanPreservesHistoryAndUnfinishedWork(t *testing.T) {
	s := service(t)
	for _, status := range []Status{"queued", "moving"} {
		add(t, s, string(status)+".wav").Status = status
	}
	for _, status := range []EditStatus{"queued", "writing"} {
		add(t, s, "edit-"+string(status)+".jpg").MetadataEdit = &DateEdit{Status: status}
	}
	move := add(t, s, "rollback.wav")
	move.Status, move.Attempt = "error", &MoveAttempt{}
	edit := add(t, s, "recover.jpg")
	edit.MetadataEdit = &DateEdit{Status: "error", Attempt: &DateEditAttempt{}}
	legacy := add(t, s, "recover.wav")
	legacy.Status = "error"
	legacy.ErrorDetails = importerr.Details(importerr.New(importerr.SourceMissing, "unverified"))
	add(t, s, "done.wav").Status = "done"
	for _, f := range s.state.Files {
		if err := os.Remove(filepath.Join(s.input, f.Path)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Files) != 8 || move.Status != "missing" || edit.Status != "missing" || legacy.Status != "missing" {
		t.Fatal(s.state.Files)
	}
	for _, f := range s.state.Files {
		if f != move && f != edit && f != legacy && f.Status == "missing" {
			t.Fatalf("unexpected status change for %s", f.Path)
		}
	}
}

func TestFailedScanDoesNotForgetFiles(t *testing.T) {
	s := service(t)
	f := add(t, s, "clip.wav")
	if err := os.Rename(s.input, s.input+"-offline"); err != nil {
		t.Fatal(err)
	}
	if err := s.scan(); err == nil {
		t.Fatal("scan succeeded without input")
	}
	if s.state.Files[f.ID] != f || f.Status != "pending" {
		t.Fatal(s.state.Files)
	}
}

func TestRemovedFileNoLongerBlocksFinalCleanup(t *testing.T) {
	s := service(t)
	f := add(t, s, "cancelled.wav")
	f.Status = "error"
	residue := add(t, s, "clip.thm")
	s.state.CleanupArmed = true
	runWork(t, s)
	if s.state.CleanupError == "" {
		t.Fatal("cleanup should wait for the failed file")
	}
	if err := os.Remove(filepath.Join(s.input, f.Path)); err != nil {
		t.Fatal(err)
	}
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
	runWork(t, s)
	if s.state.CleanupArmed || s.state.CleanupError != "" || residue.Status != "done" {
		t.Fatal(s.state.CleanupError, residue)
	}
}
