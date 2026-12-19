package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sonyTestXML = `<NonRealTimeMeta xmlns="urn:sony"><Device modelName="ZV-E10"/><Item name="gamma" value="s-log3-cine"/></NonRealTimeMeta>`

func writeSony(t *testing.T, s *Service, path, content string) {
	t.Helper()
	full := filepath.Join(s.input, path)
	if err := os.MkdirAll(filepath.Dir(full), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0640); err != nil {
		t.Fatal(err)
	}
}
func sonyCard(t *testing.T, s *Service, card string, count int) {
	t.Helper()
	root := filepath.Join(card, "PRIVATE", "M4ROOT")
	manifest := `<MediaProfile xmlns="http://xmlns.sony.net/pro/metadata/mediaprofile"><Contents>`
	for i := 1; i <= count; i++ {
		stem := fmt.Sprintf("C%04d", i)
		writeSony(t, s, filepath.Join(root, "CLIP", stem+".MP4"), "video"+sonyTestXML)
		writeSony(t, s, filepath.Join(root, "CLIP", stem+"M01.XML"), sonyTestXML)
		writeSony(t, s, filepath.Join(root, "SUB", stem+"S03.MP4"), "proxy")
		writeSony(t, s, filepath.Join(root, "THMBNL", stem+"T01.JPG"), "thumbnail")
		manifest += fmt.Sprintf(`<Material uri="./CLIP/%s.MP4"><Proxy uri="./SUB/%sS03.MP4"/><RelevantInfo type="XML" uri="./CLIP/%sM01.XML"/></Material>`, stem, stem, stem)
	}
	writeSony(t, s, filepath.Join(root, "MEDIAPRO.XML"), manifest+`</Contents></MediaProfile>`)
	writeSony(t, s, filepath.Join(root, "STATUS.BIN"), "status")
	for i := 1; i <= 6; i++ {
		writeSony(t, s, filepath.Join(card, "DCIM", fmt.Sprintf("DSC%04d.JPG", i)), "photo")
		writeSony(t, s, filepath.Join(card, "DCIM", fmt.Sprintf("DSC%04d.ARW", i)), "raw")
	}
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
}
func fileAt(t *testing.T, s *Service, path string) *File {
	t.Helper()
	for _, f := range s.state.Files {
		if f.Path == filepath.FromSlash(path) {
			return f
		}
	}
	t.Fatalf("not found %s", path)
	return nil
}
func importMedia(t *testing.T, s *Service) {
	t.Helper()
	ids := []string{}
	for _, f := range s.state.Files {
		if f.Kind != "unknown" && f.Kind != "trash" && f.Status != "done" {
			f.Date = "2026-12-16"
			f.DateRead = true
			f.MetadataRead = true
			ids = append(ids, f.ID)
		}
	}
	plan, err := s.plan(Options{IDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plan {
		if p.Error != "" {
			t.Fatal(p.Source, p.Error)
		}
	}
	for _, p := range plan {
		f := s.state.Files[p.ID]
		f.LayoutGroup = p.Group
		f.LayoutProfile = p.Profile
		f.Destination = p.Destination
		f.Status = "queued"
		copy := *f
		if err := s.execute(&copy); err != nil {
			t.Fatal(err)
		}
	}
}
func TestSonyFullCardCleanup(t *testing.T) {
	s := service(t)
	sonyCard(t, s, "card", 19)
	videos, proxies, photos, trash := 0, 0, 0, 0
	for _, f := range s.state.Files {
		switch f.Kind {
		case "videos":
			videos++
		case "proxy":
			proxies++
			if f.SonyOriginal == "" || f.Association == "" {
				t.Fatal("unpaired", f.Path)
			}
		case "photos":
			photos++
		case "trash":
			trash++
		}
	}
	if videos != 19 || proxies != 19 || photos != 12 || trash != 19 {
		t.Fatal(videos, proxies, photos, trash)
	}
	writeSony(t, s, ".hidden/aux.bin", "")
	mustScan(t, s)
	mustScan(t, s)
	importMedia(t, s)
	if err := runCleanup(s); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.input, "card")); err != nil {
		t.Fatal("cleanup without confirmation")
	}
	s.state.CleanupArmed = true
	if err := runCleanup(s); err != nil {
		t.Fatal(err)
	}
	if s.state.CleanupArmed || s.state.CleanupError != "" {
		t.Fatal(s.state.CleanupError)
	}
	entries, _ := os.ReadDir(s.input)
	for _, e := range entries {
		if e.Name() != "app" {
			t.Fatal("residue", e.Name())
		}
	}
	for i := 1; i <= 19; i++ {
		if _, err := os.Stat(filepath.Join(s.media, "2026/2026-12-16/videos/proxy", fmt.Sprintf("C%04d_proxy.mp4", i))); err != nil {
			t.Fatal(err)
		}
	}
}
func TestSonyCleanupGuardsAndRestart(t *testing.T) {
	for _, scenario := range []string{"pending", "error", "divergent XML", "changed destination", "new file", "symlink", "restart"} {
		t.Run(scenario, func(t *testing.T) {
			s := service(t)
			sonyCard(t, s, "card", 1)
			s.state.CleanupArmed = true
			if scenario != "pending" && scenario != "error" {
				importMedia(t, s)
			}
			xmlPath := "card/PRIVATE/M4ROOT/CLIP/C0001M01.XML"
			switch scenario {
			case "error":
				fileAt(t, s, "card/DCIM/DSC0001.JPG").Status = "error"
			case "divergent XML":
				writeSony(t, s, xmlPath, strings.ReplaceAll(sonyTestXML, "s-log3-cine", "rec709"))
				mustScan(t, s)
				mustScan(t, s)
			case "changed destination":
				f := fileAt(t, s, "card/PRIVATE/M4ROOT/CLIP/C0001.MP4")
				if err := os.WriteFile(filepath.Join(s.media, f.Destination), []byte("changed"), 0640); err != nil {
					t.Fatal(err)
				}
			case "new file":
				writeSony(t, s, "new.MP4", "copying")
			case "symlink":
				if err := os.Symlink(s.media, filepath.Join(s.input, "link")); err != nil {
					t.Skip(err)
				}
			case "restart":
				if err := s.save(); err != nil {
					t.Fatal(err)
				}
				var err error
				s, err = Open(s.input, s.media, s.data, time.Second, 1, Settings{})
				if err != nil {
					t.Fatal(err)
				}
				mustScan(t, s)
				mustScan(t, s)
			}
			if err := runCleanup(s); err != nil {
				t.Fatal(err)
			}
			if scenario == "restart" {
				if s.state.CleanupError != "" || s.state.CleanupArmed {
					t.Fatal(s.state.CleanupError)
				}
				return
			}
			if s.state.CleanupError == "" || !s.state.CleanupArmed {
				t.Fatal("guard did not block cleanup")
			}
			if _, err := os.Stat(filepath.Join(s.input, xmlPath)); err != nil {
				t.Fatal("XML deleted despite blocker", err)
			}
		})
	}
}
func TestSonyCardsAndOrphans(t *testing.T) {
	s := service(t)
	sonyCard(t, s, "one", 1)
	sonyCard(t, s, "two", 1)
	a := fileAt(t, s, "one/PRIVATE/M4ROOT/SUB/C0001S03.MP4")
	b := fileAt(t, s, "two/PRIVATE/M4ROOT/SUB/C0001S03.MP4")
	if a.Association == b.Association || a.SonyOriginal == b.SonyOriginal {
		t.Fatal("cards mixed")
	}
	if err := os.Remove(filepath.Join(s.input, "one/PRIVATE/M4ROOT/MEDIAPRO.XML")); err != nil {
		t.Fatal(err)
	}
	mustScan(t, s)
	if a.SonyIssue == "" {
		t.Fatal("orphan not blocked")
	}
	plan, err := s.plan(Options{IDs: []string{a.ID}})
	if err != nil || plan[0].Error == "" {
		t.Fatal(plan, err)
	}
	dji := add(t, s, "clip.LRF")
	dji.Date = "2026-12-16"
	plan, err = s.plan(Options{IDs: []string{dji.ID}})
	if err != nil || !strings.HasSuffix(plan[0].Destination, "proxy/clip.mp4") {
		t.Fatal(plan, err)
	}
}

func runCleanup(s *Service) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finalCleanup()
}

func TestSonyConfirmationAndFinalCleanup(t *testing.T) {
	s := service(t)
	sonyCard(t, s, "card", 1)
	ids := []string{}
	for _, f := range s.state.Files {
		if f.Kind != "unknown" && f.Kind != "trash" {
			f.DateRead = true
			f.MetadataRead = true
			ids = append(ids, f.ID)
		}
	}
	opts := Options{IDs: ids}
	plan, err := s.plan(opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.Expected = map[string]string{}
	for _, p := range plan {
		opts.Expected[p.ID] = p.Destination
		opts.Expected["layout:"+p.Group] = p.LayoutRevision
	}
	data, _ := json.Marshal(opts)
	response := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/api/import", bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/json")
	s.Handler().ServeHTTP(response, request)
	if response.Code != 200 || !s.state.CleanupArmed {
		t.Fatal(response.Code, response.Body.String())
	}
	for i := 0; i < len(ids); i++ {
		runWork(t, s)
	}
	if _, err := os.Stat(filepath.Join(s.input, "card/PRIVATE/M4ROOT/THMBNL/C0001T01.JPG")); err != nil {
		t.Fatal("residue deleted early")
	}
	runWork(t, s)
	if s.state.CleanupArmed || s.state.CleanupError != "" {
		t.Fatal(s.state.CleanupError)
	}
}
func TestSonyCleanupDetectsArrivalDuringVerification(t *testing.T) {
	s := service(t)
	sonyCard(t, s, "card", 1)
	importMedia(t, s)
	s.state.CleanupArmed = true
	started, release := make(chan struct{}), make(chan struct{})
	s.hashFile = func(ctx context.Context, path string) (string, error) {
		close(started)
		<-release
		return digestContext(ctx, path)
	}
	done := make(chan error, 1)
	go func() { done <- runCleanup(s) }()
	<-started
	// The queue remains readable while metadata verification streams originals.
	response := httptest.NewRecorder()
	readDone := make(chan struct{})
	go func() {
		s.Handler().ServeHTTP(response, httptest.NewRequest("GET", "/api/files", nil))
		close(readDone)
	}()
	select {
	case <-readDone:
		if response.Code != 200 {
			t.Fatal(response.Code)
		}
	case <-time.After(time.Second):
		t.Fatal("queue locked by verification")
	}
	writeSony(t, s, "new/card.bin", "new arrival")
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s.state.CleanupError == "" {
		t.Fatal("arrival ignored")
	}
	if _, err := os.Stat(filepath.Join(s.input, "card/PRIVATE/M4ROOT/CLIP/C0001M01.XML")); err != nil {
		t.Fatal("residue removed before revalidation")
	}
}
func TestSonyManifestAndCollisionGuards(t *testing.T) {
	for _, scenario := range []string{"invalid", "escape", "missing proxy", "collision"} {
		t.Run(scenario, func(t *testing.T) {
			s := service(t)
			sonyCard(t, s, "card", 1)
			manifest := "card/PRIVATE/M4ROOT/MEDIAPRO.XML"
			proxy := fileAt(t, s, "card/PRIVATE/M4ROOT/SUB/C0001S03.MP4")
			switch scenario {
			case "invalid":
				writeSony(t, s, manifest, "<MediaProfile>")
			case "escape":
				writeSony(t, s, manifest, `<MediaProfile><Contents><Material uri="./CLIP/C0001.MP4"><Proxy uri="../../../elsewhere.MP4"/></Material></Contents></MediaProfile>`)
			case "missing proxy":
				if err := os.Remove(filepath.Join(s.input, proxy.Path)); err != nil {
					t.Fatal(err)
				}
			}
			mustScan(t, s)
			mustScan(t, s)
			original := fileAt(t, s, "card/PRIVATE/M4ROOT/CLIP/C0001.MP4")
			target := proxy
			if scenario == "missing proxy" {
				if s.state.Files[proxy.ID] != nil {
					t.Fatal("removed proxy still listed")
				}
				target = original
			}
			if scenario == "collision" {
				plan, err := s.plan(Options{IDs: []string{proxy.ID}})
				if err != nil {
					t.Fatal(err)
				}
				dst := filepath.Join(s.media, plan[0].Destination)
				if err := os.MkdirAll(filepath.Dir(dst), 0750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dst, []byte("existing"), 0640); err != nil {
					t.Fatal(err)
				}
			}
			plan, err := s.plan(Options{IDs: []string{target.ID}})
			if err != nil || plan[0].Error == "" {
				t.Fatal(plan, err)
			}
		})
	}
}
func TestSonyCleanupDeletionFailureCanRetry(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	s := service(t)
	sonyCard(t, s, "card", 1)
	importMedia(t, s)
	s.state.CleanupArmed = true
	parent := filepath.Join(s.input, "card/PRIVATE/M4ROOT/CLIP")
	if err := os.Chmod(parent, 0500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(parent, 0750) }()
	if err := runCleanup(s); err != nil {
		t.Fatal(err)
	}
	if s.state.CleanupError == "" || !s.state.CleanupArmed {
		t.Fatal("deletion failure not recorded")
	}
	if err := os.Chmod(parent, 0750); err != nil {
		t.Fatal(err)
	}
	if err := runCleanup(s); err != nil {
		t.Fatal(err)
	}
	if s.state.CleanupError != "" || s.state.CleanupArmed {
		t.Fatal(s.state.CleanupError)
	}
}

// mustScan fails the test when a scan returns an error.
func mustScan(t *testing.T, s *Service) {
	t.Helper()
	if err := s.scan(); err != nil {
		t.Fatal(err)
	}
}
