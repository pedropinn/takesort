package web

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOQ001CameraNameAndPriority(t *testing.T) {
	for _, tc := range []struct {
		name, model, manual, camera string
	}{
		{"CAM_20261118022315_0068_D.JPG", "OQ001", "", "DJI 360"},
		{"card/cam_20261118022315_0068_d.jpg", "oq001", "", "DJI 360"},
		{"CAM_20261118022315_0068_D.JpG", "Oq001", "", "DJI 360"},
		{"video.OSV", "OQ001", "", "DJI 360"},
		{"video.osv", "oq001", "", "DJI 360"},
		{"CAM_20261118022315_0068_D.JPG", "Other model", "", "Other model"},
		{"video.OSV", "Other model", "", "Other model"},
		{"CAM_20261118022315_0068_D.JPG", "OQ001", "Personal camera", "Personal camera"},
		{"CAM_20261118022315_0068_D.JPG", "OQ001", "OQ001", "OQ001"},
		{"other.JPG", "OQ001", "", "OQ001"},
		{"CAM_20261118022315_0068_D.MP4", "OQ001", "", "OQ001"},
	} {
		t.Run(tc.name+tc.model+tc.manual, func(t *testing.T) {
			s := service(t)
			f := add(t, s, tc.name)
			f.Model, f.Manual = tc.model, tc.manual
			f.MetadataRead = true
			s.identify()
			wantSource := "metadados"
			if tc.manual != "" {
				wantSource = "manual"
			}
			if f.Camera != tc.camera || f.CameraSource != wantSource || f.Model != tc.model || f.Manual != tc.manual || f.Conflict {
				t.Fatalf("unexpected identification: %+v", f)
			}
			p, err := s.plan(Options{IDs: []string{f.ID}, Custom: &CustomOptions{SeparateCameras: true}})
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join("2026", f.Date, tc.camera, filepath.Base(tc.name))
			if p[0].Error != "" || p[0].Destination != want {
				t.Fatal(p)
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/files", nil))
			var state State
			if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
				t.Fatal(err)
			}
			if got := state.Files[f.ID]; got.Model != tc.model || got.Camera != tc.camera {
				t.Fatal("raw model or normalized camera lost in API", got)
			}
		})
	}
}

func TestOQ001AssociationsNormalizeBeforeComparing(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		s := service(t)
		photo := add(t, s, "CAM_20261118022315_0068_D.JPG")
		video := add(t, s, "CAM_20261118022315_0068_D.OSV")
		proxy := add(t, s, "CAM_20261118022315_0068_D.LRF")
		if explicit {
			proxy = add(t, s, "other.LRF")
			for _, f := range []*File{photo, video, proxy} {
				f.Association = "linked"
			}
		}
		photo.Model = "OQ001"
		video.Model = "DJI 360"
		s.identify()
		for _, f := range []*File{photo, video, proxy} {
			if f.Camera != "DJI 360" || f.Conflict {
				t.Fatalf("false conflict (explicit=%v): %+v", explicit, f)
			}
		}
		if photo.Model != "OQ001" || proxy.CameraSource != "associação" || proxy.AssociationCamera != "DJI 360" {
			t.Fatal(photo, proxy)
		}
		video.Model = "Other model"
		s.identify()
		if !photo.Conflict || !video.Conflict || !proxy.Conflict {
			t.Fatal("real metadata conflict lost")
		}
		video.Manual = "DJI 360"
		s.identify()
		if video.Conflict || photo.Conflict || video.CameraSource != "manual" {
			t.Fatal("manual override failed")
		}
	}
}

func TestOQ001StartupRebuildsCachedCameras(t *testing.T) {
	s := service(t)
	metadata := add(t, s, "CAM_20261118022315_0068_D.JPG")
	cached := add(t, s, "CAM_20261118022331_0069_D.LRF")
	fallback := add(t, s, "CAM_20261118115127_0070_D.JPG")
	manual := add(t, s, "CAM_20261118115142_0071_D.JPG")
	metadata.Model, metadata.Camera, metadata.MetadataRead = "OQ001", "OQ001", true
	cached.AssociationCamera, cached.Camera = "OQ001", "OQ001"
	fallback.Camera = "OQ001"
	manual.Manual, manual.Model, manual.Camera = "OQ001", "OQ001", "OQ001"
	protected := map[string]File{}
	for _, status := range []Status{"done", "queued", "moving", "missing"} {
		f := add(t, s, string(status)+".OSV")
		f.Status, f.Model, f.Camera = status, "OQ001", "OQ001"
		f.CameraSource, f.AssociationCamera = "metadados", "OQ001"
		f.Destination, f.Digest = "saved/destination", "saved hash"
		protected[f.ID] = *f
	}
	// Leave legacy derived values in the saved state, as an older version did.
	metadata.Camera, cached.Camera, cached.AssociationCamera, fallback.Camera = "OQ001", "OQ001", "OQ001", "OQ001"
	metadata.Conflict = true
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		loaded, err := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
		if err != nil {
			t.Fatal(err)
		}
		for _, old := range []*File{metadata, cached, fallback} {
			f := loaded.state.Files[old.ID]
			if f.Camera != "DJI 360" || f.Conflict || f.Model != old.Model || f.Status != old.Status || !f.FirstSeen.Equal(old.FirstSeen) {
				t.Fatalf("startup did not migrate pending identity: %+v", f)
			}
		}
		if got := loaded.state.Files[cached.ID].AssociationCamera; got != "DJI 360" {
			t.Fatal("legacy association not normalized", got)
		}
		if f := loaded.state.Files[manual.ID]; f.Camera != "OQ001" || f.Manual != "OQ001" || f.CameraSource != "manual" {
			t.Fatal("manual identity lost", f)
		}
		for id, old := range protected {
			before, err := json.Marshal(old)
			if err != nil {
				t.Fatal(err)
			}
			after, err := json.Marshal(loaded.state.Files[id])
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatalf("protected record changed: before=%+v after=%+v", old, loaded.state.Files[id])
			}
		}
	}
}

func TestOQ001RefreshRereadsRawMetadata(t *testing.T) {
	s := service(t)
	f := add(t, s, "CAM_20261118022315_0068_D.JPG")
	f.Model, f.Camera, f.AssociationCamera, f.MetadataRead = "OQ001", "OQ001", "OQ001", true
	first := f.FirstSeen
	before, err := os.ReadFile(filepath.Join(s.input, f.Path))
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the real background metadata path without depending on ExifTool
	// being installed in the development environment.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "exiftool"), []byte("#!/bin/sh\nprintf '%s' '[{\"Model\":\"OQ001\"}]'\n"), 0750); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	r := httptest.NewRequest("POST", "/api/refresh", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 || f.Camera != "DJI 360" || f.Model != "OQ001" || f.MetadataRead || f.AssociationCamera != "OQ001" {
		t.Fatal(w.Code, f)
	}
	s.metadataOne(context.Background())
	if f.Camera != "DJI 360" || f.CameraSource != "metadados" || f.Model != "OQ001" || !f.MetadataRead || !f.FirstSeen.Equal(first) {
		t.Fatal(f)
	}
	after, err := os.ReadFile(filepath.Join(s.input, f.Path))
	if err != nil || string(after) != string(before) {
		t.Fatal("original file changed", err)
	}
}
