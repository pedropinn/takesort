package web

import (
	"fmt"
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
						parts = append(parts, "photos", f.Path)
						if want := filepath.Join(parts...); p[i].Destination != want {
							t.Fatalf("got %s want %s", p[i].Destination, want)
						}
					}
				})
			}
		}
	}
}
func TestCustomMediaTypesAndDefault(t *testing.T) {
	s := service(t)
	for _, name := range []string{"A.mp4", "B.JPG", "C.ARW", "D.WAV", "E.LRF"} {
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
		want := filepath.Join("2026", "2026-05-31", f.Kind, destName)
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
