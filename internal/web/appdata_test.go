package web

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInternalDirectoriesAreNotDiscoveredOrImported(t *testing.T) {
	root := t.TempDir()
	media := filepath.Join(root, "media")
	input := filepath.Join(media, "temp")
	s, err := Open(input, media, "", time.Second, 1, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if s.data != filepath.Join(input, "app", "state") || s.previews != filepath.Join(input, "app", "previews") {
		t.Fatal(s.data, s.previews)
	}
	paths := []string{"app/state/queue.json", "app/previews/preview.JPG", "app/.hidden/keep.bin", "card/app/real.JPG"}
	for _, path := range paths {
		full := filepath.Join(input, path)
		if err = os.MkdirAll(filepath.Dir(full), 0750); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(full, []byte("keep"), 0640); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.scan(); err != nil {
		t.Fatal(err)
	}
	if len(s.state.Files) != 1 {
		t.Fatal(s.state.Files)
	}
	for _, f := range s.state.Files {
		if f.Path != "card/app/real.JPG" {
			t.Fatal(f)
		}
	}
	for _, path := range paths {
		if _, err = os.Stat(filepath.Join(input, path)); err != nil {
			t.Fatal(err)
		}
	}
	f := &File{ID: "old-internal", Path: "app/previews/preview.JPG", Kind: "photos", Date: "2026-01-01", Status: "pending"}
	s.state.Files[f.ID] = f
	if _, err = s.plan(Options{IDs: []string{f.ID}}); err == nil {
		t.Fatal("reserved input accepted")
	}
	if err = s.execute(f); err == nil {
		t.Fatal("reserved input executed")
	}
}

func TestPreviewCleanupOnSuccessfulImportAndSharedSource(t *testing.T) {
	s := service(t)
	raw := add(t, s, "DSC.ARW")
	jpg := add(t, s, "DSC.JPG")
	failed := add(t, s, "failed.JPG")
	shared, rawKey, failedKey := previewKey(raw), ownPreviewKey(raw), ownPreviewKey(failed)
	for _, key := range []string{shared, rawKey, failedKey} {
		for _, suffix := range []string{".jpg", ".missing"} {
			if err := os.WriteFile(filepath.Join(s.previews, key+suffix), []byte("cache"), 0640); err != nil {
				t.Fatal(err)
			}
		}
	}
	failed.Status, failed.Error = "error", "failed import"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	importOne := func(f *File) {
		t.Helper()
		p, err := s.plan(Options{IDs: []string{f.ID}})
		if err != nil || p[0].Error != "" {
			t.Fatal(p, err)
		}
		f.LayoutGroup, f.LayoutProfile, f.Destination, f.Status = p[0].Group, p[0].Profile, p[0].Destination, "queued"
		runWork(t, s)
		if s.state.Files[f.ID].Status != "done" {
			t.Fatal(s.state.Files[f.ID])
		}
	}
	importOne(jpg)
	raw = s.state.Files[raw.ID]
	if raw.PreviewSourceID != jpg.ID || previewKey(raw) != shared {
		t.Fatal("shared cache detached")
	}
	if _, _, err := s.ensurePreview(context.Background(), *raw, false); err != nil {
		t.Fatal("shared cache lost", err)
	}
	importOne(raw)
	for _, key := range []string{shared, rawKey} {
		for _, suffix := range []string{".jpg", ".missing"} {
			if _, err := os.Stat(filepath.Join(s.previews, key+suffix)); !os.IsNotExist(err) {
				t.Fatal("completed cache retained", err)
			}
		}
	}
	for _, suffix := range []string{".jpg", ".missing"} {
		if _, err := os.Stat(filepath.Join(s.previews, failedKey+suffix)); err != nil {
			t.Fatal("failed cache removed", err)
		}
	}
}

func TestImportFailureKeepsPreview(t *testing.T) {
	s := service(t)
	f := add(t, s, "p.JPG")
	path := filepath.Join(s.previews, ownPreviewKey(f)+".jpg")
	if err := os.WriteFile(path, []byte("cache"), 0640); err != nil {
		t.Fatal(err)
	}
	f.Destination, f.Status = "invalid/output.JPG", "queued"
	if err := os.MkdirAll(filepath.Join(s.media, "invalid"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.media, f.Destination), []byte("occupied"), 0640); err != nil {
		t.Fatal(err)
	}
	runWork(t, s)
	if s.state.Files[f.ID].Status != "error" {
		t.Fatal(s.state.Files[f.ID])
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("failure lost preview", err)
	}
}

func TestPreviewGeneratorCannotPublishAfterCompletion(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "image", true: "negative"}[fail], func(t *testing.T) {
			s := service(t)
			f := add(t, s, "p.JPG")
			file := *f
			bin := t.TempDir()
			started := filepath.Join(bin, "started")
			release := filepath.Join(bin, "release")
			finish := "printf jpeg > \"$out\""
			if fail {
				finish = "exit 1"
			}
			fakeTool(t, bin, "ffmpeg", `for arg; do out="$arg"; done
touch '`+started+`'
while [ ! -f '`+release+`' ]; do sleep 0.01; done
`+finish)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { _, _, err := s.ensurePreview(ctx, file, false); done <- err }()
			deadline := time.Now().Add(time.Second)
			for {
				if _, err := os.Stat(started); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("generator did not start")
				}
				time.Sleep(5 * time.Millisecond)
			}
			s.mu.Lock()
			f.Status = "done"
			err := s.save()
			s.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if err = s.cleanupPreviews(); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(release, nil, 0640); err != nil {
				t.Fatal(err)
			}
			<-done
			entries, err := os.ReadDir(s.previews)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatal("preview recreated after cleanup", entries)
			}
		})
	}
}

func TestImportedJPEGPreviewDoesNotAttachToNewOrChangedRaw(t *testing.T) {
	s := service(t)
	raw := add(t, s, "DSC.ARW")
	jpg := add(t, s, "DSC.JPG")
	jpg.Status = "done"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if raw.PreviewSourceID != jpg.ID {
		t.Fatal("original RAW lost its shared JPEG")
	}
	raw.Modified = raw.Modified.Add(time.Second)
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if raw.PreviewSourceID != "" {
		t.Fatal("changed RAW used an older imported JPEG")
	}
	fresh := add(t, s, "new/IMG.ARW")
	old := add(t, s, "new/IMG.JPG")
	old.Status = "done"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	fresh.PreviewSourceID, fresh.PreviewPairVersion = "", ""
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	if fresh.PreviewSourceID != "" {
		t.Fatal("new RAW attached to an old imported JPEG")
	}
}
