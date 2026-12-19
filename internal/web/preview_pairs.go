package web

import (
	"path/filepath"
	"sort"
	"strings"
)

// Called with the state lock held. Pair only within the same directory.
func (s *Service) sharePreviews() {
	jpgs := map[string]*File{}
	files := make([]*File, 0, len(s.state.Files))
	previous := map[string]string{}
	for _, f := range s.state.Files {
		if f.PreviewPairVersion == ownPreviewKey(f) {
			previous[f.ID] = f.PreviewSourceID
		}
		f.PreviewSourceID = ""
		f.PreviewSharedKey = ""
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	// Moving JPEGs keep their shared cache available to pending RAWs.
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Path))
		eligible := f.Status == StatusPending || f.Status == StatusError || f.Status == StatusQueued || f.Status == StatusMoving
		if (ext == ".jpg" || ext == ".jpeg") && eligible {
			stem := strings.TrimSuffix(f.Path, filepath.Ext(f.Path))
			if jpgs[stem] == nil {
				jpgs[stem] = f
			}
		}
	}

	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Path))
		if ext != ".arw" && ext != ".dng" {
			continue
		}
		stem := strings.TrimSuffix(f.Path, filepath.Ext(f.Path))
		jpg := jpgs[stem]
		if jpg == nil {
			imported := s.state.Files[previous[f.ID]]
			if imported != nil && imported.Status == StatusDone && imported.Error == "" && strings.TrimSuffix(imported.Path, filepath.Ext(imported.Path)) == stem {
				jpg = imported
			}
		}
		if jpg != nil {
			f.PreviewPairVersion = ownPreviewKey(f)
			f.PreviewSourceID = jpg.ID
			f.PreviewSharedKey = ownPreviewKey(jpg)
		}
	}
}
