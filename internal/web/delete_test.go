package web

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func postDelete(t *testing.T, s *Service, q deleteRequest) (int, deleteReply, string) {
	t.Helper()
	body, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/delete", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	var reply deleteReply
	if w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, reply, w.Body.String()
}

// confirmDelete reviews and confirms, as the dialog does.
func confirmDelete(t *testing.T, s *Service, ids ...string) deleteReply {
	t.Helper()
	code, review, body := postDelete(t, s, deleteRequest{IDs: ids})
	if code != 200 || len(review.Deleted) != 0 {
		t.Fatal(code, body)
	}
	code, reply, body := postDelete(t, s, deleteRequest{IDs: ids, Expected: expectedOf(review)})
	if code != 200 {
		t.Fatal(code, body)
	}
	return reply
}

func expectedOf(reply deleteReply) map[string]string {
	expected := map[string]string{}
	for _, item := range reply.Items {
		expected[item.ID] = item.Version
	}
	return expected
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

func TestDeleteRemovesSelectionAndCompanions(t *testing.T) {
	s := service(t)
	for _, name := range []string{"a/clip.LRF", "a/clip.SRT", "a/clip.THM", "a/clip.txt", "a/clip.JPG", "b/clip.LRF", "a/clip2.LRF"} {
		add(t, s, name)
	}
	video := add(t, s, "a/clip.MP4")
	audio := add(t, s, "a/voice.WAV")
	code, review, body := postDelete(t, s, deleteRequest{IDs: []string{video.ID, audio.ID, video.ID}})
	if code != 200 || len(review.Items) != 5 || !exists(t, filepath.Join(s.input, "a/clip.MP4")) {
		t.Fatal(code, body)
	}
	reply := confirmDelete(t, s, video.ID, audio.ID)
	sort.Strings(reply.Deleted)
	if got := strings.Join(reply.Deleted, " "); got != "a/clip.LRF a/clip.MP4 a/clip.SRT a/clip.THM a/voice.WAV" || len(reply.Failed) != 0 {
		t.Fatal(got, reply.Failed)
	}
	for _, name := range reply.Deleted {
		if exists(t, filepath.Join(s.input, name)) || findID(s, name) != "" {
			t.Fatal("not deleted", name)
		}
	}
	for _, name := range []string{"a/clip.txt", "a/clip.JPG", "b/clip.LRF", "a/clip2.LRF"} {
		if !exists(t, filepath.Join(s.input, name)) || findID(s, name) == "" {
			t.Fatal("unrelated file deleted", name)
		}
	}
}

func TestDeleteKeepsPairsAndSharedCompanions(t *testing.T) {
	s := service(t)
	jpg, raw := add(t, s, "p.JPG"), add(t, s, "p.ARW")
	confirmDelete(t, s, jpg.ID)
	if !exists(t, filepath.Join(s.input, raw.Path)) {
		t.Fatal("RAW deleted with its JPEG")
	}
	mp4, osv := add(t, s, "v.MP4"), add(t, s, "v.OSV")
	proxy := add(t, s, "v.LRF")
	confirmDelete(t, s, mp4.ID)
	if !exists(t, filepath.Join(s.input, proxy.Path)) {
		t.Fatal("companion of a kept video deleted")
	}
	confirmDelete(t, s, osv.ID)
	if exists(t, filepath.Join(s.input, proxy.Path)) {
		t.Fatal("companion left behind")
	}
}

func TestDeleteRefusesWithoutTouchingAnything(t *testing.T) {
	cases := map[string]func(t *testing.T, s *Service, f *File){
		"imported": func(_ *testing.T, _ *Service, f *File) { f.Status = StatusDone },
		"queued":   func(_ *testing.T, _ *Service, f *File) { f.Status = StatusQueued },
		"moving":   func(_ *testing.T, _ *Service, f *File) { f.Status = StatusMoving },
		"unstable": func(_ *testing.T, _ *Service, f *File) { f.Status = StatusUnstable },
		"missing":  func(_ *testing.T, _ *Service, f *File) { f.Status = StatusMissing },
		"recovery": func(_ *testing.T, _ *Service, f *File) {
			f.Status, f.Attempt = StatusError, &MoveAttempt{Files: map[string]string{}}
		},
		"date edit": func(_ *testing.T, _ *Service, f *File) { f.MetadataEdit = &DateEdit{Status: EditQueued} },
		"auxiliary": func(_ *testing.T, _ *Service, f *File) { f.Kind = "proxy" },
		"changed": func(t *testing.T, s *Service, f *File) {
			if err := os.WriteFile(filepath.Join(s.input, f.Path), []byte("other content"), 0640); err != nil {
				t.Fatal(err)
			}
		},
		"escape": func(_ *testing.T, _ *Service, f *File) { f.Path = "../out/imported.MP4" },
		"app":    func(_ *testing.T, _ *Service, f *File) { f.Path = "app/state.MP4" },
		"symlink": func(t *testing.T, s *Service, f *File) {
			path := filepath.Join(s.input, f.Path)
			if err := os.Rename(path, path+".real"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(path+".real", path); err != nil {
				t.Skip(err)
			}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			s := service(t)
			good, bad := add(t, s, "dir/a.MP4"), add(t, s, "dir/b.MP4")
			for _, path := range []string{filepath.Join(s.media, "imported.MP4"), filepath.Join(s.input, "app", "state.MP4")} {
				if err := os.WriteFile(path, []byte("original media content"), 0640); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, bad.Modified, bad.Modified); err != nil {
					t.Fatal(err)
				}
			}
			expected := map[string]string{good.ID: deleteVersion(good), bad.ID: deleteVersion(bad)}
			change(t, s, bad)
			code, _, body := postDelete(t, s, deleteRequest{IDs: []string{good.ID, bad.ID}, Expected: expected})
			if code != 409 {
				t.Fatal(code, body)
			}
			for _, path := range []string{filepath.Join(s.input, "dir/a.MP4"), filepath.Join(s.input, "dir/b.MP4"), filepath.Join(s.media, "imported.MP4"), filepath.Join(s.input, "app", "state.MP4")} {
				if !exists(t, path) {
					t.Fatal("deleted despite refusal", path)
				}
			}
			if s.state.Files[good.ID] == nil || s.state.Files[bad.ID] == nil {
				t.Fatal("record lost")
			}
		})
	}
}

func TestDeleteRequiresTheReviewedList(t *testing.T) {
	s := service(t)
	video := add(t, s, "clip.MP4")
	_, review, _ := postDelete(t, s, deleteRequest{IDs: []string{video.ID}})
	add(t, s, "clip.LRF") // arrives while the dialog is open
	if code, _, body := postDelete(t, s, deleteRequest{IDs: []string{video.ID}, Expected: expectedOf(review)}); code != 409 {
		t.Fatal(code, body)
	}
	if !exists(t, filepath.Join(s.input, "clip.MP4")) || !exists(t, filepath.Join(s.input, "clip.LRF")) {
		t.Fatal("deleted something the user did not review")
	}
	if code, _, _ := postDelete(t, s, deleteRequest{}); code != 400 {
		t.Fatal("empty selection accepted", code)
	}
}

func TestDeleteReportsPartialFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	s := service(t)
	ok, locked := add(t, s, "ok/a.MP4"), add(t, s, "locked/b.MP4")
	add(t, s, "locked/b.LRF")
	dir := filepath.Join(s.input, "locked")
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0750) }()
	reply := confirmDelete(t, s, ok.ID, locked.ID)
	if len(reply.Deleted) != 1 || reply.Deleted[0] != "ok/a.MP4" || len(reply.Failed) != 2 {
		t.Fatal(reply)
	}
	if s.state.Files[locked.ID] == nil || s.state.Files[ok.ID] != nil {
		t.Fatal("records do not match the disk")
	}
	if err := os.Chmod(dir, 0750); err != nil {
		t.Fatal(err)
	}
	if reply = confirmDelete(t, s, locked.ID); len(reply.Deleted) != 2 || len(reply.Failed) != 0 {
		t.Fatal("retry failed", reply)
	}
}

func TestDeletedSonyOriginalDoesNotBlockCleanup(t *testing.T) {
	for _, manifest := range []bool{true, false} {
		s := service(t)
		sonyCard(t, s, "card", 2)
		root := "card/PRIVATE/M4ROOT/"
		video := fileAt(t, s, root+"CLIP/C0001.MP4")
		if !manifest {
			for _, f := range s.state.Files {
				f.SonyOriginal, f.SonyXML = "", ""
			}
		}
		confirmDelete(t, s, video.ID)
		if exists(t, filepath.Join(s.input, root+"CLIP/C0001M01.XML")) || !exists(t, filepath.Join(s.input, root+"CLIP/C0002M01.XML")) {
			t.Fatal("wrong sidecar deleted")
		}
		if manifest == exists(t, filepath.Join(s.input, root+"SUB/C0001S03.MP4")) {
			t.Fatal("unexpected proxy state, manifest:", manifest)
		}
		mustScan(t, s)
		mustScan(t, s)
		importMedia(t, s)
		s.state.CleanupArmed = true
		if err := runCleanup(s); err != nil {
			t.Fatal(err)
		}
		if s.state.CleanupArmed || s.state.CleanupError != "" {
			t.Fatal(s.state.CleanupError)
		}
	}
}
