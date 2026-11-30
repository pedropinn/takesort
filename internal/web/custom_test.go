package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomCombinations(t *testing.T) {
	for _, merge := range []bool{false, true} {
		for _, exact := range []bool{false, true} {
			for _, camera := range []bool{false, true} {
				t.Run(fmt.Sprintf("merge=%v/exact=%v/camera=%v", merge, exact, camera), func(t *testing.T) {
					s := service(t)
					a := add(t, s, "first.JPG")
					a.Date = "2026-05-31"
					a.DateSource = dateManual
					a.Manual = "DJI 360"
					b := add(t, s, "second.ARW")
					b.Date = "2026-06-01"
					b.DateSource = dateManual
					b.Manual = "ZV-E10"
					s.identify()
					o := Options{IDs: []string{b.ID, a.ID}, Custom: &CustomOptions{MergeDays: merge, ExactDays: exact, SeparateCameras: camera, Description: "xpto"}, Descriptions: map[string]string{a.Date: "day one", b.Date: "day two"}}
					p, e := s.plan(o)
					if exact && !merge {
						if e == nil {
							t.Fatal("accepted exact days without merge")
						}
						return
					}
					if e != nil {
						t.Fatal(e)
					}
					for i, f := range []*File{b, a} {
						day := f.Date
						description := o.Descriptions[day]
						if merge {
							day = a.Date
							description = "xpto"
						}
						parts := []string{"2026", day + " " + description}
						if exact {
							parts = append(parts, f.Date[5:])
						}
						if camera {
							parts = append(parts, f.Camera)
						}
						parts = append(parts, "photos")
						if f == b {
							parts = append(parts, "raw")
						}
						parts = append(parts, f.Path)
						if want := filepath.Join(parts...); p[i].Destination != want {
							t.Fatalf("got %s want %s", p[i].Destination, want)
						}
					}
				})
			}
		}
	}
}

func TestCustomPhotoImportUsesReviewedDestinations(t *testing.T) {
	s := service(t)
	cases := []struct{ name, destination string }{
		{"photo.JPG", "2026/2026-05-31/photos/photo.JPG"},
		{"sony.aRw", "2026/2026-05-31/photos/raw/sony.aRw"},
		{"photo.DNG", "2026/2026-05-31/photos/raw/photo.DNG"},
	}
	o := Options{Custom: &CustomOptions{}, Expected: map[string]string{}}
	for _, c := range cases {
		f := add(t, s, c.name)
		f.Date, f.DateSource = "2026-05-31", dateManual
		o.IDs = append(o.IDs, f.ID)
		o.Expected[f.ID] = c.destination
	}
	request := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", path, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	var preview []PlanItem
	if err := json.Unmarshal(request("/api/plan").Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		if preview[i].Destination != c.destination {
			t.Fatalf("preview: %+v", preview[i])
		}
	}
	request("/api/import")
	for range cases {
		runWork(t, s)
	}
	for i, c := range cases {
		if f := s.state.Files[o.IDs[i]]; f.Status != "done" || f.Destination != c.destination {
			t.Fatalf("import: %+v", f)
		}
		content, err := os.ReadFile(filepath.Join(s.media, c.destination))
		if err != nil || string(content) != "original media content" {
			t.Fatalf("%s: %q %v", c.destination, content, err)
		}
		if _, err := os.Stat(filepath.Join(s.input, c.name)); !os.IsNotExist(err) {
			t.Fatalf("source not removed: %s: %v", c.name, err)
		}
	}
}
func TestCustomMediaTypesAndDefault(t *testing.T) {
	s := service(t)
	for _, tt := range []struct{ name, directory string }{
		{"A.mp4", "videos"}, {"B.JPG", "photos"}, {"C.ARW", "photos/raw"},
		{"D.WAV", "audio"}, {"E.LRF", "videos/proxy"}, {"F.dNg", "photos/raw"}, {"G.arw", "photos/raw"},
	} {
		name := tt.name
		f := add(t, s, name)
		f.Date = "2026-05-31"
		f.DateSource = dateManual
		p, e := s.plan(Options{IDs: []string{f.ID}, Custom: &CustomOptions{}})
		if e != nil {
			t.Fatal(e)
		}
		destName := name
		if f.Kind == "proxy" {
			destName = "E.mp4"
		}
		want := filepath.Join("2026", "2026-05-31", tt.directory, destName)
		if p[0].Destination != want {
			t.Fatal(p[0])
		}
	}
	f := s.state.Files[findID(s, "A.mp4")]
	p, e := s.plan(Options{IDs: []string{f.ID}, Layout: "default"})
	if e != nil || p[0].Destination != "2026/2026-05-31/A.mp4" {
		t.Fatal(p, e)
	}
}
func findID(s *Service, path string) string {
	for id, f := range s.state.Files {
		if f.Path == path {
			return id
		}
	}
	return ""
}
func TestCustomYearsCorrectionsAndConflicts(t *testing.T) {
	s := service(t)
	a := add(t, s, "a.JPG")
	b := add(t, s, "b.JPG")
	a.Date = "2026-05-31"
	a.DateSource = dateManual
	b.Date = "2027-05-31"
	b.DateSource = dateManual
	o := Options{IDs: []string{b.ID, a.ID}, Custom: &CustomOptions{MergeDays: true, ExactDays: true}}
	if _, e := s.plan(o); e == nil {
		t.Fatal("accepted ambiguous MM-DD")
	}
	o.Dates = map[string]string{b.ID: "2027-06-01"}
	p, e := s.plan(o)
	if e != nil {
		t.Fatal(e)
	}
	if p[0].Destination != "2026/2026-05-31/06-01/photos/b.JPG" {
		t.Fatal(p)
	}
	o.Custom.Description = "../escape"
	if _, e := s.plan(o); e == nil {
		t.Fatal("accepted unsafe suffix")
	}
	o.Custom.Description = ""
	o.Dates[b.ID] = "2026-01-01"
	p, e = s.plan(o)
	if e != nil || !strings.HasPrefix(p[0].Destination, "2026/2026-01-01/") {
		t.Fatal(p, e)
	}
	c := add(t, s, "card/a.JPG")
	c.Date = a.Date
	c.DateSource = dateManual
	o.IDs = []string{a.ID, c.ID}
	o.Custom.ExactDays = false
	p, e = s.plan(o)
	if e != nil {
		t.Fatal(e)
	}
	if p[1].Error == "" {
		t.Fatal("merged filename collision ignored")
	}
}
