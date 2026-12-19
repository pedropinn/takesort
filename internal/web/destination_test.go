package web

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func nestedService(t *testing.T) *Service {
	t.Helper()
	root := t.TempDir()
	media := filepath.Join(root, "media")
	s, err := Open(filepath.Join(media, "temp"), media, filepath.Join(root, "state"), time.Second, 1, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func TestNestedInboxImportAndScan(t *testing.T) {
	s := nestedService(t)
	f := add(t, s, "clip.WAV")
	f.Date = "2026-11-17"
	f.DateSource = dateManual
	plan, err := s.plan(Options{IDs: []string{f.ID}, Layout: "default"})
	if err != nil || plan[0].Error != "" {
		t.Fatal(plan, err)
	}
	f.Destination = plan[0].Destination
	f.Status = "queued"
	runWork(t, s)
	if _, err := os.Stat(filepath.Join(s.media, f.Destination)); err != nil {
		t.Fatal(err)
	}
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
	for _, file := range s.state.Files {
		if file.Status != "done" {
			t.Fatal("output rediscovered", file)
		}
	}
}
func TestNestedInboxRejectsUnsafeDestinations(t *testing.T) {
	for _, status := range []Status{"queued", "moving"} {
		t.Run(string(status), func(t *testing.T) {
			s := nestedService(t)
			f := add(t, s, "clip.WAV")
			f.Date = "2026-11-17"
			f.DateSource = dateManual
			plan, err := s.plan(Options{IDs: []string{f.ID}, Subfolder: "temp", Layout: "default"})
			if err == nil && (len(plan) == 0 || plan[0].Error == "") {
				t.Fatal("inbox destination accepted", plan, err)
			}
			f.Destination = "temp/nested/output.WAV"
			f.Status = status
			f.Attempt = &MoveAttempt{Files: map[string]string{}}
			if err := s.execute(f); err == nil {
				t.Fatal("unsafe execution accepted")
			}
			if _, err := os.Stat(filepath.Join(s.input, f.Path)); err != nil {
				t.Fatal("source changed", err)
			}
			if _, err := os.Stat(filepath.Join(s.media, f.Destination)); !os.IsNotExist(err) {
				t.Fatal("destination created", err)
			}
		})
	}
}
func TestDirectoryOverlapRules(t *testing.T) {
	for _, parts := range [][3]string{{"media", "media", "state"}, {"root", "root/media", "state"}, {"media/temp", "media", "media/state"}, {"media/temp", "media", "media/temp/state"}, {"media/temp", "media", ""}} {
		root := t.TempDir()
		if _, err := Open(filepath.Join(root, parts[0]), filepath.Join(root, parts[1]), filepath.Join(root, parts[2]), time.Second, 1, Settings{}); err == nil {
			t.Fatal("unsafe overlap accepted", parts)
		}
	}
}
