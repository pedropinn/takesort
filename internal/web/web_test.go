package web

import (
	"bytes"
	"encoding/json"
	"github.com/pinn/takesort/internal/classifier"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func service(t *testing.T) *Service {
	t.Helper()
	root := t.TempDir()
	s, e := Open(filepath.Join(root, "in"), filepath.Join(root, "out"), filepath.Join(root, "state"), time.Second, 1)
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
	f.Model = "ZV-E10"
	s.identify()
	p, e := s.plan(Options{IDs: []string{f.ID}, Layout: "type/camera", Descriptions: map[string]string{f.Date: "trilha guararema"}})
	if e != nil {
		t.Fatal(e)
	}
	if p[0].Destination != "2026/2026-04-04 trilha guararema/photos/ZV-E10/DSC.ARW" {
		t.Fatal(p)
	}
	p, e = s.plan(Options{IDs: []string{f.ID}, Layout: "none"})
	if e != nil || p[0].Destination != "2026/2026-04-04/DSC.ARW" {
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
	a.FirstSeen = now
	a.Model = "360"
	s.state.Options = Options{Descriptions: map[string]string{a.Date: "ignored"}, Layout: "type/camera"}
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	s2, e := Open(s.input, s.media, s.data, time.Second, 1)
	if e != nil {
		t.Fatal(e)
	}
	s2.now = func() time.Time { return now.Add(30 * 24 * time.Hour) }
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
	if f.Status != "queued" || !strings.Contains(f.Destination, " mecanica/videos/") {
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
