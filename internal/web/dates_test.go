package web

import (
	"fmt"
	"github.com/pinn/takesort/internal/capturedate"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCAMDatesStayConsistentAcrossFormats(t *testing.T) {
	s := service(t)
	ids := []string{}
	for i, ext := range []string{"WAV", "OSV", "LRF", "JPG"} {
		name := "CAM_20261119105342_0077_D." + ext
		f := add(t, s, name)
		other := time.Date(2026, 11, 25+i, 0, 30, 0, 0, time.UTC)
		if e := os.Chtimes(filepath.Join(s.input, name), other, other); e != nil {
			t.Fatal(e)
		}
		ids = append(ids, f.ID)
	}
	if e := s.scan(); e != nil {
		t.Fatal(e)
	}
	for _, id := range ids {
		f := s.state.Files[id]
		if f.Date != f.Modified.In(capturedate.Location()).Format("2006-01-02") || f.DateSource != dateModtime {
			t.Fatal(f)
		}
	}
	for _, o := range []Options{{IDs: ids, Layout: "default"}, {IDs: ids, Custom: &CustomOptions{MergeDays: true, ExactDays: true, SeparateCameras: true}}} {
		p, e := s.plan(o)
		if e != nil {
			t.Fatal(e)
		}
		for _, item := range p {
			if !strings.HasPrefix(item.Destination, "2026/") {
				t.Fatal(item)
			}
		}
	}
}
func TestLegacyDateMigrationPreservesProtectedRecords(t *testing.T) {
	s := service(t)
	ids := map[Status]string{}
	for i, status := range []Status{"pending", "error", "unstable", "queued", "moving", "done", "missing"} {
		f := add(t, s, fmt.Sprintf("CAM_20261119105342_%04d_D.OSV", i))
		ids[status] = f.ID
	}
	other := add(t, s, "DJI_20261119105342_0001_D.MP4")
	for _, f := range s.state.Files {
		f.Date = "2026-11-30"
		f.DateSource = ""
		f.Destination = "saved/destination"
		f.Digest = "saved digest"
	}
	for status, id := range ids {
		s.state.Files[id].Status = status
	}
	first := s.state.Files[ids["pending"]].FirstSeen
	if e := s.save(); e != nil {
		t.Fatal(e)
	}
	loaded, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil {
		t.Fatal(e)
	}
	for status, id := range ids {
		f := loaded.state.Files[id]
		want := "2026-11-30"
		source := dateLegacy
		if status == "pending" || status == "error" || status == "unstable" {
			want = f.Modified.In(capturedate.Location()).Format("2006-01-02")
			source = dateModtime
		}
		if f.Date != want || f.DateSource != source || f.Status != status || f.Destination != "saved/destination" || f.Digest != "saved digest" {
			t.Fatal(status, f)
		}
	}
	if !loaded.state.Files[ids["pending"]].FirstSeen.Equal(first) {
		t.Fatal("deadline changed")
	}
	if f := loaded.state.Files[other.ID]; f.Date != "2026-11-30" || f.DateSource != dateLegacy {
		t.Fatal("ambiguous legacy correction lost", f)
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil {
		t.Fatal(e)
	}
	if reopened.state.Files[ids["pending"]].DateSource != dateModtime {
		t.Fatal("migration not persisted")
	}
}
func TestManualDateSurvivesRefreshAndRestart(t *testing.T) {
	s := service(t)
	f := add(t, s, "CAM_20261119105342_0077_D.OSV")
	body := fmt.Sprintf(`{"ids":["%s"],"date":"2026-01-02"}`, f.ID)
	r := httptest.NewRequest("POST", "http://example/api/update", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if e := s.refreshMode("all"); e != nil {
		t.Fatal(e)
	}
	if f.Date != "2026-01-02" || f.DateSource != dateManual {
		t.Fatal(f)
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if e != nil {
		t.Fatal(e)
	}
	if reopened.state.Files[f.ID].Date != "2026-01-02" || reopened.state.Files[f.ID].DateSource != dateManual {
		t.Fatal("manual date lost")
	}
}
func TestModtimeDateRecomputedOnChange(t *testing.T) {
	s := service(t)
	f := add(t, s, "clip.mp4")
	first := f.FirstSeen
	target := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	if e := os.Chtimes(filepath.Join(s.input, f.Path), target, target); e != nil {
		t.Fatal(e)
	}
	if e := s.refreshMode("all"); e != nil {
		t.Fatal(e)
	}
	if f.Date != f.Modified.Format("2006-01-02") || f.DateSource != dateModtime || !f.FirstSeen.Equal(first) {
		t.Fatal(f)
	}
}
