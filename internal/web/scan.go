package web

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pinn/takesort/internal/appdata"
	"github.com/pinn/takesort/internal/classifier"
	"github.com/pinn/takesort/internal/importerr"
)

func kind(path string) string {
	switch classifier.ClassifyInput(path) {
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
	s.pruneHistory()
	found := map[string]bool{}
	// Index the files still tracked in the inbox once per scan, instead of a
	// linear search over the whole state for every walked file.
	active := make(map[string]*File, len(s.state.Files))
	for _, f := range s.state.Files {
		if f.Status != StatusDone {
			active[f.Path] = f
		}
	}
	e := filepath.WalkDir(s.input, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == s.input {
			if !d.IsDir() {
				return fmt.Errorf("entrada não é um diretório: %s", path)
			}
			return nil
		}
		if appdata.Contains(path, appdata.Root(s.input)) {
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
		s.observe(path, rel, st, active[rel])
		return nil
	})
	if e != nil {
		return e
	}
	// Only a complete walk can establish that a source was removed.
	for path := range s.observations {
		if !found[path] {
			delete(s.observations, path)
		}
	}
	for id, f := range s.state.Files {
		if found[f.Path] || f.Status == StatusDone || f.Status == StatusQueued || f.Status == StatusMoving {
			continue
		}
		if edit := f.MetadataEdit; edit != nil && (edit.Status == EditQueued || edit.Status == EditWriting) {
			continue
		}
		if f.needsRecovery() {
			f.Status = StatusMissing
			continue
		}
		delete(s.state.Files, id)
	}
	for _, f := range s.state.Files {
		stem := strings.TrimSuffix(f.Path, filepath.Ext(f.Path))
		f.PreviewDependency = ""
		for _, ext := range []string{".LRF", ".LRV", ".lrf", ".lrv"} {
			if found[stem+ext] {
				o := s.observations[stem+ext]
				f.PreviewDependency = fmt.Sprintf("%s:%d:%d", ext, o.Size, o.Modified.UnixNano())
				break
			}
		}
	}
	s.associateSony()
	s.identify()
	return s.save()
}

// observe records one stability check of an inbox file and updates or creates
// its record. old is the tracked record for rel, if any.
func (s *Service) observe(path, rel string, st os.FileInfo, old *File) {
	obs := s.observations[rel]
	if obs.Size == st.Size() && obs.Modified.Equal(st.ModTime()) {
		obs.Count++
	} else {
		obs = observation{Size: st.Size(), Modified: st.ModTime(), Count: 1}
	}
	s.observations[rel] = obs
	if old != nil {
		old.Kind = kind(path)
		if old.MetadataEdit != nil && (old.MetadataEdit.Status == EditQueued || old.MetadataEdit.Status == EditWriting) {
			return
		}
		if old.Status == StatusMoving || old.Status == StatusQueued {
			return
		}
		if old.Size != st.Size() || !old.Modified.Equal(st.ModTime()) {
			old.Size = st.Size()
			old.Modified = st.ModTime()
			old.MetadataRead = false
			old.DateRead = false
			old.MetadataVersion++
			old.MetadataAttempts = 0
			old.MetadataNext = time.Time{}
			old.MetadataErrors = nil
			s.enrollMetadata(old)
			old.Status = StatusUnstable
		}
		if obs.Count < s.checks && old.Status == StatusPending {
			old.Status = StatusUnstable
		}
		if obs.Count >= s.checks && st.Size() > 0 && (old.Status == StatusUnstable || old.Status == StatusMissing) {
			old.Status = StatusPending
		}
		if auxiliaryKind(old.Kind) {
			// Edits that failed before proxies became auxiliary no longer matter.
			if old.Kind == "proxy" {
				old.MetadataEdit = nil
			}
			old.MetadataRead, old.DateRead = true, true
			old.MetadataErrors = nil
		}
		refreshDate(old)
		return
	}
	if obs.Count < s.checks || (st.Size() == 0 && !auxiliaryKind(kind(path))) {
		return
	}
	date, source := automaticDate(rel, st.ModTime())
	f := &File{ID: newID(), Path: rel, Size: st.Size(), Modified: st.ModTime(), FirstSeen: s.now(), Date: date, DateSource: source, Kind: kind(path), Status: StatusPending}
	if auxiliaryKind(f.Kind) {
		f.MetadataRead, f.DateRead = true, true
	}
	s.enrollMetadata(f)
	s.state.Files[f.ID] = f
}

func (f *File) needsRecovery() bool {
	if f.Attempt != nil || (f.MetadataEdit != nil && f.MetadataEdit.Attempt != nil) {
		return true
	}
	// Legacy moves may lack a journal even though the destination is unverified.
	for _, detail := range f.ErrorDetails {
		if detail.Code == importerr.SourceMissing {
			return true
		}
	}
	return false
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
		if f.Status == StatusDone || f.Status == StatusMissing || f.Status == StatusQueued || f.Status == StatusMoving {
			continue
		}
		f.Camera = ""
		f.CameraSource = ""
		f.Conflict = false
		// Proxies only inherit the camera; they never decide or dispute it.
		own := f.Kind != "proxy"
		if own && f.Manual != "" {
			f.Camera = f.Manual
			f.CameraSource = "manual"
		} else if own && f.Model != "" {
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
	files := []*File{}
	for _, f := range s.state.Files {
		if metadataPending(f) && !f.MetadataNext.After(s.now()) {
			files = append(files, f)
		}
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].Date != files[j].Date {
			return files[i].Date < files[j].Date
		}
		return files[i].Path < files[j].Path
	})
	id := ""
	if len(files) > 0 {
		id = files[0].ID
	}
	s.mu.Unlock()
	if id != "" {
		_ = s.checkMetadata(ctx, id)
	}
}
func (s *Service) refreshMode(mode string) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if mode != "metadata" {
		if err := s.scan(); err != nil {
			return err
		}
	}
	if mode == "new" {
		return nil
	}
	active := false
	for _, f := range s.state.Files {
		if metadataPending(f) && f.MetadataCycle == s.state.MetadataCycle {
			active = true
			break
		}
	}
	if !active {
		s.state.MetadataCycle++
	}
	for _, f := range s.state.Files {
		if f.Status != StatusPending && f.Status != StatusError && f.Status != StatusUnstable {
			continue
		}
		if !metadataPending(f) {
			f.MetadataVersion++
			f.MetadataAttempts = 0
			f.MetadataNext = time.Time{}
			f.MetadataErrors = nil
		}
		f.MetadataRead = false
		f.DateRead = false
		f.MetadataCycle = s.state.MetadataCycle
		if mode == "all" && s.now().Sub(s.lastFullRefresh) > 2*time.Second {
			f.PreviewGeneration++
		}
	}
	if mode == "all" {
		s.lastFullRefresh = s.now()
	}
	return s.save()
}
