package web

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var previewMu sync.Mutex

func previewKey(f *File) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d:%d:%s", f.ID, f.Size, f.Modified.UnixNano(), f.PreviewGeneration, f.PreviewDependency))))
}
func (s *Service) servePreview(w http.ResponseWriter, r *http.Request, path, key string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	if r.URL.Query().Get("v") == key {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	http.ServeFile(w, r, path)
}
func (s *Service) preview(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	f := s.state.Files[r.PathValue("id")]
	if f == nil {
		s.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	file := *f
	s.mu.Unlock()
	key := previewKey(&file)
	cache := filepath.Join(s.data, "previews")
	dest := filepath.Join(cache, key+".jpg")
	negative := filepath.Join(cache, key+".missing")
	if _, err := safePath(s.data, filepath.Join("previews", key+".jpg")); err != nil {
		http.NotFound(w, r)
		return
	}
	if _, err := safePath(s.data, filepath.Join("previews", key+".missing")); err != nil {
		http.NotFound(w, r)
		return
	}
	if _, err := os.Stat(dest); err == nil {
		s.servePreview(w, r, dest, key)
		return
	}
	if st, err := os.Stat(negative); err == nil && time.Since(st.ModTime()) < 15*time.Minute {
		http.Error(w, "Miniatura indisponível", 404)
		return
	}
	previewMu.Lock()
	defer previewMu.Unlock()
	if r.Context().Err() != nil {
		return
	}
	if _, err := os.Stat(dest); err == nil {
		s.servePreview(w, r, dest, key)
		return
	}
	if st, err := os.Stat(negative); err == nil && time.Since(st.ModTime()) < 15*time.Minute {
		http.Error(w, "Miniatura indisponível", 404)
		return
	}
	if file.Status != "pending" && file.Status != "error" && file.Status != "queued" {
		http.NotFound(w, r)
		return
	}
	source, err := safePath(s.input, file.Path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err = os.MkdirAll(cache, 0750); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	temp, err := os.CreateTemp(cache, ".preview-*")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	name := temp.Name() + ".jpg"
	temp.Close()
	os.Remove(temp.Name())
	defer os.Remove(name)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err = s.generatePreview(ctx, file, source, name); err != nil {
		if r.Context().Err() == nil {
			_ = os.WriteFile(negative, nil, 0640)
		}
		http.Error(w, "Miniatura indisponível", 404)
		return
	}
	s.mu.Lock()
	current := s.state.Files[file.ID]
	valid := current != nil && previewKey(current) == key
	s.mu.Unlock()
	if !valid {
		http.Error(w, "Arquivo atualizado; carregue novamente", 409)
		return
	}
	// Recheck source and selected proxy fingerprints before publishing.
	st, err := os.Stat(source)
	if err != nil || st.Size() != file.Size || !st.ModTime().Equal(file.Modified) || previewDependency(s.input, file.Path) != file.PreviewDependency {
		http.Error(w, "Arquivo alterado", 409)
		return
	}
	if err = os.Rename(name, dest); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	s.trimPreviews(cache, dest)
	s.servePreview(w, r, dest, key)
}
func (s *Service) trimPreviews(cache, keep string) {
	type entry struct {
		path string
		size int64
		used time.Time
	}
	list := []entry{}
	var total int64
	entries, _ := os.ReadDir(cache)
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		path := filepath.Join(cache, e.Name())
		if strings.HasSuffix(path, ".missing") && time.Since(st.ModTime()) > 15*time.Minute {
			os.Remove(path)
			continue
		}
		list = append(list, entry{path, st.Size(), st.ModTime()})
		total += st.Size()
	}
	sort.Slice(list, func(i, j int) bool { return list[i].used.Before(list[j].used) })
	limit := s.previewLimit
	if limit <= 0 {
		limit = 512 << 20
	}
	for _, e := range list {
		if total <= limit {
			break
		}
		if e.path != keep {
			if os.Remove(e.path) == nil {
				total -= e.size
			}
		}
	}
}

func (s *Service) generatePreview(ctx context.Context, file File, source, dest string) error {
	var e error
	ext := strings.ToLower(filepath.Ext(source))
	if ext == ".arw" || ext == ".dng" {
		b, err := exec.CommandContext(ctx, "exiftool", "-b", "-PreviewImage", source).Output()
		if err == nil && len(b) > 0 {
			e = os.WriteFile(dest, b, 0640)
		} else {
			e = errors.New("sem JPEG incorporado")
		}
	} else {
		// Prefer an exact-basename camera proxy without modifying it.
		stem := strings.TrimSuffix(source, filepath.Ext(source))
		for _, ext := range []string{".LRF", ".LRV", ".lrf", ".lrv"} {
			candidate := stem + ext
			rel, _ := filepath.Rel(s.input, candidate)
			if p, err := safePath(s.input, rel); err == nil {
				if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
					source = p
					break
				}
			}
		}
		e = exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-i", source, "-frames:v", "1", "-threads", "1", "-vf", "scale=480:320:force_original_aspect_ratio=decrease", "-y", dest).Run()
	}
	return e
}

func previewDependency(root, path string) string {
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	for _, ext := range []string{".LRF", ".LRV", ".lrf", ".lrv"} {
		if full, err := safePath(root, stem+ext); err == nil {
			if st, e := os.Stat(full); e == nil && st.Mode().IsRegular() {
				return fmt.Sprintf("%s:%d:%d", ext, st.Size(), st.ModTime().UnixNano())
			}
		}
	}
	return ""
}
