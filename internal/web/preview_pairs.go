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
	for _, f := range s.state.Files {
		f.PreviewSourceID = ""
		f.PreviewSharedKey = ""
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	// Prefer a pending JPEG; keep a completed JPEG as a cache source while its RAW is pending.
	for _, completed := range []bool{false, true} {
		for _, f := range files {
			ext := strings.ToLower(filepath.Ext(f.Path))
			eligible := f.Status == "pending" || f.Status == "error" || f.Status == "queued"
			if completed {
				eligible = f.Status == "done" && f.Error == ""
			}
			if (ext == ".jpg" || ext == ".jpeg") && eligible {
				stem := strings.TrimSuffix(f.Path, filepath.Ext(f.Path))
				if jpgs[stem] == nil {
					jpgs[stem] = f
				}
			}
		}
	}
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Path))
		if ext != ".arw" && ext != ".dng" {
			continue
		}
		if jpg := jpgs[strings.TrimSuffix(f.Path, filepath.Ext(f.Path))]; jpg != nil {
			f.PreviewSourceID = jpg.ID
			f.PreviewSharedKey = ownPreviewKey(jpg)
		}
	}
}
