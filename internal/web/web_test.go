package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/pinn/takesort/internal/classifier"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func service(t *testing.T) *Service {
	t.Helper()
	root := t.TempDir()
	s, e := Open(filepath.Join(root, "in"), filepath.Join(root, "out"), filepath.Join(root, "state"), time.Second, 1, Settings{})
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func add(t *testing.T, s *Service, name string) *File {
	t.Helper()
	path := filepath.Join(s.input, name)
	if e := os.MkdirAll(filepath.Dir(path), 0750); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(path, []byte("original media content"), 0640); e != nil {
		t.Fatal(e)
	}
	if e := s.scan(); e != nil {
		t.Fatal(e)
	}
	for _, f := range s.state.Files {
		if f.Path == name {
			return f
		}
	}
	t.Fatal("not discovered")
	return nil
}
func TestCameraAssociation(t *testing.T) {
	s := service(t)
	a := add(t, s, "card/DSC001.ARW")
	b := add(t, s, "card/DSC001.JPG")
	c := add(t, s, "other/DSC001.JPG")
	if b.Camera != "Sony" {
		t.Fatal("extension fallback did not reach associated JPEG")
	}
	a.Model = "ZV-E10"
	s.identify()
	if b.Camera != "ZV-E10" || b.CameraSource != "associação" || c.Camera != "" {
		t.Fatal(a, b, c)
	}
	b.Model = "Other"
	s.identify()
	if !a.Conflict || !b.Conflict {
		t.Fatal("metadata conflict lost")
	}
	b.Manual = "ZV-E10"
	s.identify()
	if a.Conflict || b.CameraSource != "manual" {
		t.Fatal("manual override failed")
	}
	b.Detached = true
	b.Manual = ""
	b.Model = ""
	s.identify()
	if b.Camera != "" {
		t.Fatal("detached file inherited camera")
	}
}
func TestLayoutsAndSuffix(t *testing.T) {
	s := service(t)
	f := add(t, s, "DSC.ARW")
	f.Date = "2026-04-04"
	f.DateSource = dateManual
	f.Model = "ZV-E10"
	s.identify()
	p, e := s.plan(Options{IDs: []string{f.ID}, Layout: "type/camera", Descriptions: map[string]string{f.Date: "trilha guararema"}})
	if e != nil {
		t.Fatal(e)
	}
	if p[0].Destination != "2026/2026-04-04 trilha guararema/ZV-E10/raw/DSC.ARW" {
		t.Fatal(p)
	}
	p, e = s.plan(Options{IDs: []string{f.ID}, Layout: "none"})
	if e != nil || p[0].Destination != "2026/2026-04-04/raw/DSC.ARW" {
		t.Fatal(p, e)
	}
	_, e = s.plan(Options{IDs: []string{f.ID}, Layout: "none", Descriptions: map[string]string{f.Date: "../../escape"}})
	if e == nil {
		t.Fatal("accepted traversal")
	}
	if classifier.Classify("A.OSV") != classifier.Video || classifier.Classify("A.ARW") != classifier.PhotoRAW {
		t.Fatal("format support")
	}
}
func runWork(t *testing.T, s *Service) {
	t.Helper()
	s.mu.Lock()
	e := s.work()
	s.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
}
func TestDeadlinePersistsAndImportsDefault(t *testing.T) {
	s := service(t)
	now := time.Date(2026, 4, 4, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	a := add(t, s, "A.OSV")
	unknown := add(t, s, "A.odd")
	a.Date = "2026-04-04"
	a.DateSource = dateManual
	a.MetadataEdit = &DateEdit{Status: "done", Applied: a.Date}
	a.FirstSeen = now
	a.Model = "360"
	s.state.Options = Options{Descriptions: map[string]string{a.Date: "ignored"}, Layout: "type/camera"}
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	s2, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil {
		t.Fatal(e)
	}
	s2.now = func() time.Time { return now.Add(30 * 24 * time.Hour) }
	for range s2.state.Files {
		s2.metadataOne(context.Background())
	}
	s2.now = func() time.Time { return now.Add(30*24*time.Hour + 3*time.Second) }
	for range s2.state.Files {
		s2.metadataOne(context.Background())
	}
	runWork(t, s2)
	if s2.state.Files[a.ID].Destination != "2026/2026-04-04/A.OSV" || s2.state.Files[unknown.ID].Status != "pending" {
		t.Fatal(s2.state)
	}
	runWork(t, s2)
	if s2.state.Files[a.ID].Status != "done" {
		t.Fatal(s2.state.Files[a.ID])
	}
	if _, e = os.Stat(filepath.Join(s.input, a.Path)); !os.IsNotExist(e) {
		t.Fatal("source remains")
	}
	b, e := os.ReadFile(filepath.Join(s.media, "2026/2026-04-04/A.OSV"))
	if e != nil || string(b) != "original media content" {
		t.Fatal(string(b), e)
	}
}
func TestRecoveryDoesNotOverwrite(t *testing.T) {
	s := service(t)
	f := add(t, s, "A.mp4")
	f.Destination = "2026/A.mp4"
	src := filepath.Join(s.input, f.Path)
	dst := filepath.Join(s.media, f.Destination)
	if e := os.MkdirAll(filepath.Dir(dst), 0750); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(dst, []byte("other content"), 0640); e != nil {
		t.Fatal(e)
	}
	f.Status = "queued"
	runWork(t, s)
	if s.state.Files[f.ID].Status != "error" {
		t.Fatal("collision accepted")
	}
	if _, e := os.Stat(src); e != nil {
		t.Fatal(e)
	}
	// Simulate termination after destination creation and before source removal.
	if e := os.WriteFile(dst, []byte("original media content"), 0640); e != nil {
		t.Fatal(e)
	}
	f = s.state.Files[f.ID]
	f.Status = "moving"
	f.Digest, _ = digest(src)
	runWork(t, s)
	if s.state.Files[f.ID].Status != "done" {
		t.Fatal(s.state.Files[f.ID])
	}
}
func TestHTTPAndPathSecurity(t *testing.T) {
	s := service(t)
	f := add(t, s, "A.mp4")
	handler := s.Handler()
	body := `{"ids":["` + f.ID + `"],"layout":"none"}`
	req := httptest.NewRequest("POST", "http://example/api/plan", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatal(w.Code)
	}
	req = httptest.NewRequest("POST", "http://example/api/plan", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "A.mp4") {
		t.Fatal(w.Code, w.Body.String())
	}
	outside := t.TempDir()
	if e := os.Symlink(outside, filepath.Join(s.media, "link")); e != nil {
		t.Fatal(e)
	}
	if _, e := safePath(s.media, "link/x"); e == nil {
		t.Fatal("followed symlink")
	}
	if _, e := safePath(s.media, "../x"); e == nil {
		t.Fatal("escaped root")
	}
}
func TestMutationAndStability(t *testing.T) {
	s := service(t)
	f := add(t, s, "A.mp4")
	first := f.FirstSeen
	if e := os.WriteFile(filepath.Join(s.input, f.Path), []byte("changed content bigger"), 0640); e != nil {
		t.Fatal(e)
	}
	if e := os.Chtimes(filepath.Join(s.input, f.Path), first.Add(time.Hour), first.Add(time.Hour)); e != nil {
		t.Fatal(e)
	}
	s.checks = 2
	if e := s.scan(); e != nil {
		t.Fatal(e)
	}
	if f.Status != "unstable" || !f.FirstSeen.Equal(first) {
		t.Fatal(f)
	}
	if e := s.scan(); e != nil {
		t.Fatal(e)
	}
	if f.Status != "pending" {
		t.Fatal(f)
	}
}

func TestAssociationSurvivesSourceImport(t *testing.T) {
	s := service(t)
	a := add(t, s, "DSC.ARW")
	b := add(t, s, "DSC.JPG")
	a.Model = "ZV-E10"
	s.identify()
	a.Status = "done"
	s.identify()
	if b.Camera != "ZV-E10" {
		t.Fatal("lost associated camera after source import")
	}
}
func TestConfirmAndExecuteHTTP(t *testing.T) {
	s := service(t)
	f := add(t, s, "A.mp4")
	body := `{"ids":["` + f.ID + `"],"layout":"type/camera","descriptions":{"` + f.Date + `":"mecanica"}}`
	var opts Options
	if err := json.Unmarshal([]byte(body), &opts); err != nil {
		t.Fatal(err)
	}
	plan, err := s.plan(opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.Expected = map[string]string{f.ID: plan[0].Destination}
	encoded, err := json.Marshal(opts)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "http://example/api/import", bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if f.Status != "queued" || !strings.Contains(f.Destination, " mecanica/") {
		t.Fatal(f)
	}
	runWork(t, s)
	if s.state.Files[f.ID].Status != "done" {
		t.Fatal(s.state.Files[f.ID])
	}
	if _, e := os.Stat(filepath.Join(s.media, f.Destination)); e != nil {
		t.Fatal(e)
	}
}

func TestDJI360Identification(t *testing.T) {
	s := service(t)
	names := []string{"CAM_20261117030821_0061_D.JPG", "CAM_20261117030821_0061_D.LRF", "CAM_20261117030821_0061_D.WAV", "other.OSV"}
	for _, name := range names {
		f := add(t, s, name)
		if f.Camera != "DJI 360" {
			t.Fatal(name, f.Camera)
		}
	}
	unrelated := add(t, s, "DJI_20261117030821_0061_D.LRF")
	if unrelated.Camera != "" {
		t.Fatal("generic DJI proxy mislabeled")
	}
	original := add(t, s, "pair.OSV")
	proxy := add(t, s, "pair.LRF")
	if original.Camera != "DJI 360" || proxy.Camera != "DJI 360" || proxy.CameraSource != "associação" {
		t.Fatal(original, proxy)
	}
	original.Model = "Other model"
	s.identify()
	if proxy.Camera != "Other model" {
		t.Fatal("metadata priority lost")
	}
	original.Manual = "Custom"
	s.identify()
	if proxy.Camera != "Custom" {
		t.Fatal("manual priority lost")
	}
}
func TestPublishFallbacks(t *testing.T) {
	for _, mode := range []string{"hardlink", "cross-device", "unsupported-link", "exclusive-copy"} {
		t.Run(mode, func(t *testing.T) {
			s := service(t)
			f := add(t, s, "CAM_20261117030821_0061_D.LRF")
			f.Date = "2026-11-17"
			f.DateSource = dateManual
			switch mode {
			case "cross-device":
				s.link = func(a, b string) error {
					if strings.HasPrefix(a, s.input) {
						return syscall.EXDEV
					}
					return os.Link(a, b)
				}
			case "unsupported-link", "exclusive-copy":
				s.link = func(_, _ string) error { return syscall.EPERM }
			}
			if mode == "exclusive-copy" {
				s.renameNoReplace = func(_, _ string) error { return syscall.ENOSYS }
			}
			p, e := s.plan(Options{IDs: []string{f.ID}, Layout: "type/camera"})
			if e != nil {
				t.Fatal(e)
			}
			f.Destination = p[0].Destination
			f.Status = "queued"
			src := filepath.Join(s.input, f.Path)
			before, e := os.Stat(src)
			if e != nil {
				t.Fatal(e)
			}
			runWork(t, s)
			got := s.state.Files[f.ID]
			if got.Status != "done" {
				t.Fatal(got.Error)
			}
			dst := filepath.Join(s.media, f.Destination)
			after, e := os.Stat(dst)
			if e != nil {
				t.Fatal(e)
			}
			if !strings.HasSuffix(dst, "CAM_20261117030821_0061_D.mp4") {
				t.Fatal(dst)
			}
			if mode == "hardlink" && !os.SameFile(before, after) {
				t.Fatal("hardlink optimization lost")
			}
			entries, e := os.ReadDir(filepath.Dir(dst))
			if e != nil || len(entries) != 1 {
				t.Fatal("temporary left behind", entries, e)
			}
			if _, e = os.Stat(src); !os.IsNotExist(e) {
				t.Fatal("source remains")
			}
		})
	}
}
func TestPublishRejectsPermissionAndConflicts(t *testing.T) {
	for _, code := range []error{syscall.EACCES, syscall.ENOSPC, syscall.EEXIST} {
		s := service(t)
		f := add(t, s, "A.WAV")
		s.link = func(_, _ string) error { return code }
		f.Destination = "A.WAV"
		f.Status = "queued"
		runWork(t, s)
		if s.state.Files[f.ID].Status != "error" {
			t.Fatal(code)
		}
		if _, e := os.Stat(filepath.Join(s.input, f.Path)); e != nil {
			t.Fatal(e)
		}
	}
	s := service(t)
	f := add(t, s, "A.WAV")
	f.Digest, _ = digest(filepath.Join(s.input, f.Path))
	dst := filepath.Join(s.media, "A.WAV")
	if e := os.WriteFile(dst, []byte("existing"), 0640); e != nil {
		t.Fatal(e)
	}
	if e := copyExclusiveContext(context.Background(), filepath.Join(s.input, f.Path), dst, f, nil); !errors.Is(e, os.ErrExist) {
		t.Fatal("overwrote existing destination", e)
	}
	b, _ := os.ReadFile(dst)
	if string(b) != "existing" {
		t.Fatal(string(b))
	}
}
func TestRecoverVerifiedTemporary(t *testing.T) {
	s := service(t)
	f := add(t, s, "A.LRF")
	src := filepath.Join(s.input, f.Path)
	f.Digest, _ = digest(src)
	f.Status = "moving"
	f.Destination = "A.mp4"
	temp := filepath.Join(s.media, ".takesort-"+f.ID)
	if e := copyExclusiveContext(context.Background(), src, temp, f, nil); e != nil {
		t.Fatal(e)
	}
	s.link = func(_, _ string) error { return syscall.EPERM }
	s.renameNoReplace = func(_, _ string) error { return syscall.ENOSYS }
	runWork(t, s)
	if s.state.Files[f.ID].Status != "done" {
		t.Fatal(s.state.Files[f.ID])
	}
	if _, e := os.Stat(temp); !os.IsNotExist(e) {
		t.Fatal("temporary not removed")
	}
}

func TestRefreshRebuildsDerivedState(t *testing.T) {
	s := service(t)
	f := add(t, s, "CAM_20260825110015_0004_D.LRF")
	first := f.FirstSeen
	f.Camera = ""
	f.CameraSource = ""
	f.Model = "Obsolete metadata"
	f.MetadataRead = true
	f.AssociationCamera = "Obsolete association"
	f.Status = "error"
	f.Error = "old link failure"
	f.Destination = "old/proxy.mp4"
	f.Digest = "journal hash"
	manual := add(t, s, "manual.JPG")
	manual.Manual = "Personal camera"
	manual.Date = "2026-01-01"
	manual.DateSource = dateManual
	manual.Association = "my-group"
	moving := add(t, s, "moving.mp4")
	moving.Status = "moving"
	moving.Model = "Moving camera"
	moving.Error = "keep journal"
	moving.Destination = "active.mp4"
	done := add(t, s, "done.mp4")
	done.Status = "done"
	done.Model = "Archived camera"
	s.state.Options = Options{Layout: "type/camera", Descriptions: map[string]string{"2026-01-01": "trip"}}
	cache := s.previews
	if e := os.MkdirAll(cache, 0750); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(cache, "old.jpg"), []byte("old preview"), 0640); e != nil {
		t.Fatal(e)
	}
	request := httptest.NewRequest("POST", "http://example/api/refresh", strings.NewReader("{}"))
	request.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, request)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if f.Camera != "Obsolete metadata" || f.Error != "old link failure" || f.Status != "error" || f.MetadataRead || f.Model != "Obsolete metadata" || !f.FirstSeen.Equal(first) {
		t.Fatal(f)
	}
	if f.Destination != "old/proxy.mp4" || f.Digest != "journal hash" {
		t.Fatal("move journal discarded")
	}
	if manual.Manual != "Personal camera" || manual.Date != "2026-01-01" || manual.Association != "my-group" || s.state.Options.Descriptions["2026-01-01"] != "trip" {
		t.Fatal("user edits lost")
	}
	if moving.Status != "moving" || moving.Model != "Moving camera" || moving.Error != "keep journal" || moving.Destination != "active.mp4" {
		t.Fatal("active job changed")
	}
	if done.Model != "Archived camera" || done.Status != "done" {
		t.Fatal("completed file changed")
	}
	if _, e := os.Stat(filepath.Join(cache, "old.jpg")); e != nil {
		t.Fatal("cache should age out incrementally", e)
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil {
		t.Fatal(e)
	}
	if reopened.state.Files[f.ID].Camera != "Obsolete metadata" {
		t.Fatal("refresh was not persisted")
	}
}
