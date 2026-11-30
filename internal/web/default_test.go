package web

import (
	"path/filepath"
	"testing"
)

func TestDefaultDescriptionsPreserveAutomaticFolders(t *testing.T) {
	s := service(t)
	cases := []struct{ name, sub string }{
		{"A.mp4", ""}, {"B.OSV", ""}, {"C.JPG", "photos/jpeg"}, {"D.ARW", "photos/raw"}, {"E.DNG", "photos/raw"}, {"F.WAV", "audio"}, {"G.LRF", "videos/proxy"},
	}
	ids := []string{}
	for _, c := range cases {
		f := add(t, s, c.name)
		f.Date = "2026-11-17"
		f.DateSource = dateManual
		f.Manual = "DJI 360"
		ids = append(ids, f.ID)
	}
	other := add(t, s, "H.JPG")
	other.Date = "2026-11-18"
	other.DateSource = dateManual
	unselected := add(t, s, "not-selected.JPG")
	unselected.Date = "2026-11-19"
	unselected.DateSource = dateManual
	ids = append(ids, other.ID)
	p, e := s.plan(Options{IDs: ids, Layout: "default", Descriptions: map[string]string{"2026-11-17": "  trilha guararema  ", "2026-11-18": ""}})
	if e != nil {
		t.Fatal(e)
	}
	if len(p) != len(ids) {
		t.Fatal("unselected files included")
	}
	for i, c := range cases {
		name := c.name
		if name == "G.LRF" {
			name = "G.mp4"
		}
		want := filepath.Join("2026", "2026-11-17 trilha guararema", c.sub, name)
		if p[i].Destination != want {
			t.Fatalf("got %s want %s", p[i].Destination, want)
		}
	}
	if want := "2026/2026-11-18/photos/jpeg/H.JPG"; p[len(p)-1].Destination != want {
		t.Fatal(p[len(p)-1])
	}
	if _, e = s.plan(Options{IDs: ids, Layout: "default", Descriptions: map[string]string{"2026-11-17": "../escape"}}); e == nil {
		t.Fatal("unsafe day description accepted")
	}
}
func TestDefaultAndCustomDescriptionsStaySeparate(t *testing.T) {
	s := service(t)
	f := add(t, s, "A.mp4")
	f.Date = "2026-11-17"
	f.DateSource = dateManual
	s.state.Options = Options{Custom: &CustomOptions{MergeDays: true, ExactDays: true, SeparateCameras: true, Description: "custom"}, Subfolder: "custom-root", Descriptions: map[string]string{f.Date: "custom-day"}}
	p, e := s.plan(Options{IDs: []string{f.ID}, Layout: "default", Descriptions: map[string]string{f.Date: "default-day"}})
	if e != nil || p[0].Destination != "2026/2026-11-17 default-day/A.mp4" {
		t.Fatal(p, e)
	}
	// Automatic deadline processing supplies neither descriptions nor custom options.
	p, e = s.plan(Options{IDs: []string{f.ID}, Layout: "default"})
	if e != nil || p[0].Destination != "2026/2026-11-17/A.mp4" {
		t.Fatal(p, e)
	}
}
