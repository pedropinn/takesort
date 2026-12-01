package web

import (
	"bytes"
	"encoding/json"
	"github.com/pinn/takesort/internal/classifier"
	"github.com/pinn/takesort/internal/layout"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAdaptiveSuccessiveWebImports(t *testing.T) {
	s := service(t)
	a := add(t, s, "a.WAV")
	a.Date = "2026-01-01"
	a.DateSource = dateManual
	plan, e := s.plan(Options{IDs: []string{a.ID}})
	if e != nil {
		t.Fatal(e)
	}
	a.Destination = plan[0].Destination
	a.LayoutGroup = plan[0].Group
	a.LayoutProfile = plan[0].Profile
	a.Status = "queued"
	runWork(t, s)
	if s.state.Files[a.ID].Status != "done" {
		t.Fatal(s.state.Files[a.ID])
	}
	v := add(t, s, "v.mp4")
	v.Date = a.Date
	v.DateSource = dateManual
	plan, e = s.plan(Options{IDs: []string{v.ID}})
	if e != nil || len(plan[0].Moves) != 1 {
		t.Fatal(plan, e)
	}
	v.Destination = plan[0].Destination
	v.LayoutGroup = plan[0].Group
	v.LayoutProfile = plan[0].Profile
	v.Status = "queued"
	runWork(t, s)
	if s.state.Files[v.ID].Status != "done" {
		t.Fatal(s.state.Files[v.ID])
	}
	if s.state.Files[a.ID].Destination != "2026/2026-01-01/audio/a.WAV" {
		t.Fatal(s.state.Files[a.ID])
	}
	if _, e = os.Stat(filepath.Join(s.media, s.state.Files[a.ID].Destination)); e != nil {
		t.Fatal(e)
	}
}

func TestAdaptiveCustomProfilesArePerFinalGroup(t *testing.T) {
	for _, c := range []struct {
		name                 string
		custom               CustomOptions
		wantVideo, wantPhoto string
	}{
		{"merged", CustomOptions{MergeDays: true}, "videos/clip.mp4", "photo/p.JPG"},
		{"exact-days", CustomOptions{MergeDays: true, ExactDays: true}, "01-01/clip.mp4", "01-02/p.JPG"},
		{"cameras", CustomOptions{MergeDays: true, SeparateCameras: true}, "VideoCam/clip.mp4", "PhotoCam/p.JPG"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := service(t)
			v := add(t, s, "clip.mp4")
			p := add(t, s, "p.JPG")
			v.Date, v.DateSource, v.Manual = "2026-01-01", dateManual, "VideoCam"
			p.Date, p.DateSource, p.Manual = "2026-01-02", dateManual, "PhotoCam"
			s.identify()
			plan, err := s.plan(Options{IDs: []string{v.ID, p.ID}, Custom: &c.custom})
			if err != nil {
				t.Fatal(err)
			}
			prefix := "2026/2026-01-01/"
			if plan[0].Destination != prefix+c.wantVideo || plan[1].Destination != prefix+c.wantPhoto {
				t.Fatal(plan)
			}
		})
	}
}
func TestAdaptiveConfirmationRejectsChangedReorganization(t *testing.T) {
	s := service(t)
	group := "2026/2026-01-01"
	previous := group + "/sound.WAV"
	if err := os.MkdirAll(filepath.Join(s.media, group), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.media, previous), []byte("audio"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := s.layout.Register(layout.Entry{ID: "old-audio", Group: group, Path: previous, Kind: classifier.Audio}); err != nil {
		t.Fatal(err)
	}
	v := add(t, s, "clip.mp4")
	v.Date, v.DateSource = "2026-01-01", dateManual
	o := Options{IDs: []string{v.ID}}
	plan, err := s.plan(o)
	if err != nil {
		t.Fatal(err)
	}
	o.Expected = map[string]string{v.ID: plan[0].Destination, "layout:" + group: plan[0].LayoutRevision}
	// Another previously authorized import has already completed this move.
	if err = s.layout.Apply(group, plan[0].Profile, nil); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/import", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	s.Handler().ServeHTTP(w, r)
	if w.Code != 409 || s.state.Files[v.ID].Status != "pending" {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestAdaptiveGroupCannotBeConfirmedWhileQueued(t *testing.T) {
	s := service(t)
	a := add(t, s, "a.mp4")
	b := add(t, s, "b.JPG")
	a.Date, a.DateSource, b.Date, b.DateSource = "2026-01-01", dateManual, "2026-01-01", dateManual
	p, err := s.plan(Options{IDs: []string{a.ID}})
	if err != nil {
		t.Fatal(err)
	}
	a.LayoutGroup, a.LayoutProfile, a.Destination, a.Status = p[0].Group, p[0].Profile, p[0].Destination, "queued"
	if _, err = s.plan(Options{IDs: []string{b.ID}}); err == nil {
		t.Fatal("busy group accepted")
	}
}
