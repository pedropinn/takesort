package web

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinn/takesort/internal/classifier"
)

// auxiliary reports files that are never imported: they stay in the inbox to
// support the originals (previews, Sony sidecars) and leave with the final
// cleanup. A proxy whose import began in an older version keeps blocking the
// cleanup until that move is settled.
func auxiliary(f *File) bool {
	if f.Kind == "proxy" {
		return f.Status != StatusMoving && !f.needsRecovery()
	}
	return auxiliaryKind(f.Kind)
}

func auxiliaryKind(kind string) bool {
	return kind == "unknown" || kind == "trash" || kind == "proxy"
}

func effectiveKind(f *File) classifier.FileType {
	switch f.Kind {
	case "proxy":
		return classifier.Proxy
	case "videos":
		return classifier.Video
	case "trash":
		return classifier.Trash
	case "audio":
		return classifier.Audio
	}
	return classifier.Classify(f.Path)
}
func (s *Service) itemKind(id, path string) classifier.FileType {
	if f := s.state.Files[id]; f != nil {
		return effectiveKind(f)
	}
	return classifier.Classify(path)
}
func sonyRoot(path string) string {
	parts := strings.Split(filepath.ToSlash(path), "/")
	for i := 0; i+1 < len(parts); i++ {
		if strings.EqualFold(parts[i], "PRIVATE") && strings.EqualFold(parts[i+1], "M4ROOT") {
			return filepath.FromSlash(strings.Join(parts[:i+2], "/"))
		}
	}
	return ""
}

// associateSony uses only explicit, unambiguous references from each card.
// It runs under the queue lock and persists through the normal scan save.
func (s *Service) associateSony() {
	byPath := map[string]*File{}
	ambiguous := map[string]bool{}
	for _, f := range s.state.Files {
		key := strings.ToLower(filepath.Clean(f.Path))
		previous := byPath[key]
		if previous != nil && previous.Status != StatusDone && f.Status != StatusDone {
			ambiguous[key] = true
		}
		if previous == nil || previous.Status == StatusDone || f.Status != StatusDone {
			byPath[key] = f
		}
	}
	for _, manifest := range s.state.Files {
		root := sonyRoot(manifest.Path)
		if root == "" || !strings.EqualFold(filepath.Dir(manifest.Path), root) || !strings.EqualFold(filepath.Base(manifest.Path), "MEDIAPRO.XML") {
			continue
		}
		path, err := safePath(s.input, manifest.Path)
		if err != nil {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.Size() > 4<<20 {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var doc struct {
			XMLName   xml.Name `xml:"MediaProfile"`
			Materials []struct {
				URI   string `xml:"uri,attr"`
				Proxy struct {
					URI string `xml:"uri,attr"`
				} `xml:"Proxy"`
				Info []struct {
					URI  string `xml:"uri,attr"`
					Type string `xml:"type,attr"`
				} `xml:"RelevantInfo"`
			} `xml:"Contents>Material"`
		}
		if xml.Unmarshal(data, &doc) != nil {
			continue
		}
		resolve := func(uri string) *File {
			if uri == "" || strings.ContainsAny(uri, "\\:") || filepath.IsAbs(uri) {
				return nil
			}
			rel := filepath.Clean(filepath.Join(root, filepath.FromSlash(uri)))
			if !strings.HasPrefix(strings.ToLower(rel), strings.ToLower(root)+string(filepath.Separator)) {
				return nil
			}
			key := strings.ToLower(rel)
			if ambiguous[key] {
				return nil
			}
			if f := byPath[key]; f != nil && f.Status != StatusMissing {
				return f
			}
			return nil
		}
		owners := map[string]int{}
		for _, m := range doc.Materials {
			if p := resolve(m.Proxy.URI); p != nil {
				owners[p.ID]++
			}
		}
		for _, m := range doc.Materials {
			original := resolve(m.URI)
			if original == nil || original.Kind != "videos" {
				continue
			}
			for _, info := range m.Info {
				if strings.EqualFold(info.Type, "XML") {
					if f := resolve(info.URI); f != nil {
						original.SonyXML = f.Path
						f.SonyOriginal = original.Path
					}
				}
			}
			proxy := resolve(m.Proxy.URI)
			if proxy == nil || owners[proxy.ID] != 1 || proxy.Kind != "proxy" {
				continue
			}
			proxy.SonyOriginal = original.Path
			if !original.Detached && !proxy.Detached && (original.Association == "" || original.Association == "sony:"+original.Path) && (proxy.Association == "" || proxy.Association == "sony:"+original.Path) {
				original.Association = "sony:" + original.Path
				proxy.Association = original.Association
			}
		}
	}
}
