package web

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/classifier"
)

func kind(path string) string {
	switch classifier.Classify(path) {
	case classifier.Video:
		return "videos"
	case classifier.PhotoJPEG, classifier.PhotoRAW:
		return "photos"
	case classifier.Audio:
		return "audio"
	case classifier.Proxy:
		return "proxy"
	case classifier.Trash:
		return "trash"
	}
	return "unknown"
}
func (s *Service) scan() error {
	found := map[string]bool{}
	e := filepath.WalkDir(s.input, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == s.input {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(s.input, path)
		found[rel] = true
		obs := s.observations[rel]
		if obs.Size == st.Size() && obs.Modified.Equal(st.ModTime()) {
			obs.Count++
		} else {
			obs = observation{Size: st.Size(), Modified: st.ModTime(), Count: 1}
		}
		s.observations[rel] = obs
		var old *File
		for _, f := range s.state.Files {
			if f.Path == rel && f.Status != "done" {
				old = f
				break
			}
		}
		if old != nil {
			if old.Status == "moving" || old.Status == "queued" {
				return nil
			}
			if old.Size != st.Size() || !old.Modified.Equal(st.ModTime()) {
				old.Size = st.Size()
				old.Modified = st.ModTime()
				old.MetadataRead = false
				old.DateRead = false
				old.Model = ""
				old.Status = "unstable"
			}
			if obs.Count < s.checks && old.Status == "pending" {
				old.Status = "unstable"
			}
			if obs.Count >= s.checks && st.Size() > 0 && (old.Status == "unstable" || old.Status == "missing") {
				old.Status = "pending"
			}
			refreshDate(old)
			return nil
		}
		if obs.Count < s.checks || st.Size() == 0 {
			return nil
		}
		date, source := automaticDate(rel, st.ModTime())
		f := &File{ID: newID(), Path: rel, Size: st.Size(), Modified: st.ModTime(), FirstSeen: s.now(), Date: date, DateSource: source, Kind: kind(path), Status: "pending"}
		s.state.Files[f.ID] = f
		return nil
	})
	if e != nil {
		return e
	}
	for _, f := range s.state.Files {
		if !found[f.Path] && f.Status != "done" && f.Status != "moving" {
			f.Status = "missing"
		}
	}
	s.identify()
	return s.save()
}
func metadata(ctx context.Context, path string) string {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, "exiftool", "-j", "-s", "-Model", "-CameraModelName", path).Output()
	if e != nil {
		return ""
	}
	var rows []map[string]any
	if json.Unmarshal(b, &rows) != nil || len(rows) == 0 {
		return ""
	}
	for _, key := range []string{"Model", "CameraModelName"} {
		if v, ok := rows[0][key].(string); ok && component(strings.TrimSpace(v)) == nil {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

var dji360Name = regexp.MustCompile(`(?i)^CAM_[0-9]{14}_[0-9]+_D\.(JPG|LRF|WAV|OSV)$`)

// cameraName translates the observed model code only for recognized DJI 360
// files. The original metadata and explicit manual assignments stay untouched.
func cameraName(path, model string) string {
	if strings.EqualFold(strings.TrimSpace(model), "OQ001") {
		if camera, _ := cameraFallback(path); camera == "DJI 360" {
			return camera
		}
	}
	return model
}

func cameraFallback(path string) (string, string) {
	if strings.EqualFold(filepath.Ext(path), ".osv") {
		return "DJI 360", "extensão"
	}
	if dji360Name.MatchString(filepath.Base(path)) {
		return "DJI 360", "nome do arquivo"
	}
	if strings.EqualFold(filepath.Ext(path), ".arw") {
		return "Sony", "extensão"
	}
	return "", ""
}
func (s *Service) identify() {
	groups := map[string][]*File{}
	for _, f := range s.state.Files {
		if f.Status == "done" || f.Status == "missing" || f.Status == "queued" || f.Status == "moving" {
			continue
		}
		f.Camera = ""
		f.CameraSource = ""
		f.Conflict = false
		if f.Manual != "" {
			f.Camera = f.Manual
			f.CameraSource = "manual"
		} else if f.Model != "" {
			f.Camera = cameraName(f.Path, f.Model)
			f.CameraSource = "metadados"
		}
		key := f.Association
		if key == "" {
			key = "auto:" + strings.TrimSuffix(f.Path, filepath.Ext(f.Path))
		}
		if f.Detached && f.Association == "" {
			key = "single:" + f.ID
		}
		groups[key] = append(groups[key], f)
	}
	for _, g := range groups {
		cameras := map[string]bool{}
		for _, f := range g {
			if f.Camera != "" {
				cameras[f.Camera] = true
			}
		}
		if len(cameras) > 1 {
			for _, f := range g {
				f.Conflict = true
			}
			continue
		}
		for camera := range cameras {
			for _, f := range g {
				if f.Camera == "" {
					f.Camera = camera
					f.CameraSource = "associação"
					f.AssociationCamera = camera
				}
			}
		}
		fallback, fallbackSource := "", ""
		conflict := false
		for _, f := range g {
			camera, source := cameraFallback(f.Path)
			if camera != "" {
				if fallback != "" && fallback != camera {
					conflict = true
				}
				fallback, fallbackSource = camera, source
			}
		}
		for _, f := range g {
			if f.Camera == "" && f.AssociationCamera != "" && (!f.Detached || f.Association != "") {
				f.AssociationCamera = cameraName(f.Path, f.AssociationCamera)
				f.Camera = f.AssociationCamera
				f.CameraSource = "associação"
			}
			if f.Camera == "" && fallback != "" && !conflict {
				f.Camera = fallback
				own, _ := cameraFallback(f.Path)
				if own == fallback {
					f.CameraSource = fallbackSource
				} else {
					f.CameraSource = "associação"
				}
			}
		}
	}
}

// metadataOne runs outside the state lock so slow media never blocks HTTP requests.
func (s *Service) metadataOne(ctx context.Context) {
	s.mu.Lock()
	var snapshot File
	for _, f := range s.state.Files {
		if (f.Status == "pending" || f.Status == "error") && (!f.MetadataRead || (capturedate.Eligible(f.Path) && !f.DateRead)) {
			snapshot = *f
			break
		}
	}
	s.mu.Unlock()
	if snapshot.ID == "" {
		return
	}
	full, e := safePath(s.input, snapshot.Path)
	if e != nil {
		return
	}
	model := snapshot.Model
	if !snapshot.MetadataRead {
		model = metadata(ctx, full)
	}
	s.resolveDate(&snapshot, full)
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.state.Files[snapshot.ID]
	if f == nil || !f.Modified.Equal(snapshot.Modified) || f.Size != snapshot.Size || (f.Status != "pending" && f.Status != "error") {
		return
	}
	if !f.MetadataRead {
		f.Model = model
		f.MetadataRead = true
	}
	if !f.DateRead {
		applyResolvedDate(f, snapshot)
	}
	s.identify()
	_ = s.save()
}

// refresh invalidates derived data, never user choices, deadlines or move journals.
// Metadata extraction stays in the background; fallback rules apply immediately.
func (s *Service) refresh() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.scan(); err != nil {
		return err
	}
	for _, f := range s.state.Files {
		if f.Status == "done" || f.Status == "queued" || f.Status == "moving" {
			continue
		}
		f.Model = ""
		f.MetadataRead = false
		f.DateRead = false
		f.AssociationCamera = ""
		if f.Status == "pending" || f.Status == "unstable" || f.Status == "error" {
			f.Error = ""
			if f.Status == "error" {
				f.Status = "unstable"
				if o := s.observations[f.Path]; o.Count >= s.checks && o.Size > 0 {
					f.Status = "pending"
				}
			}
		}
	}
	s.identify()
	return s.save()
}
