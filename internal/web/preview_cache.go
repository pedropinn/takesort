package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/pinn/takesort/internal/classifier"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func previewKey(f *File) string {
	if f.PreviewSharedKey != "" {
		return f.PreviewSharedKey
	}
	return ownPreviewKey(f)
}
func ownPreviewKey(f *File) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("v2:%s:%d:%d:%d:%s", f.ID, f.Size, f.Modified.UnixNano(), f.PreviewGeneration, f.PreviewDependency))))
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
	path, _, err := s.ensurePreview(r.Context(), file, false)
	if err != nil {
		http.Error(w, "Miniatura indisponível", http.StatusNotFound)
		return
	}
	s.servePreview(w, r, path, previewKey(&file))
}

// ensurePreview shares cache publication and a single generation slot between
// HTTP and the anticipatory worker. Cache hits never wait for generation.
func (s *Service) ensurePreview(ctx context.Context, file File, background bool) (string, bool, error) {
	if file.PreviewSourceID != "" {
		s.mu.Lock()
		source := s.state.Files[file.PreviewSourceID]
		var jpg File
		if source != nil {
			jpg = *source
		}
		s.mu.Unlock()
		if source != nil {
			path, processed, err := s.ensureOwnPreview(ctx, jpg, background)
			if err == nil || !processed || ctx.Err() != nil {
				return path, processed, err
			}
		}
	}
	return s.ensureOwnPreview(ctx, file, background)
}
func (s *Service) ensureOwnPreview(ctx context.Context, file File, background bool) (string, bool, error) {
	key := ownPreviewKey(&file)
	if !s.previewNeeded(key) {
		return "", true, errors.New("arquivo já importado")
	}
	cache := s.previews
	dest := filepath.Join(cache, key+".jpg")
	negative := filepath.Join(cache, key+".missing")
	cached := func() (bool, error) {
		for _, suffix := range []string{".jpg", ".missing"} {
			if _, err := safePath(s.input, filepath.Join("app", "previews", key+suffix)); err != nil {
				return true, err
			}
		}
		if _, err := os.Stat(dest); err == nil {
			return true, nil
		}
		if st, err := os.Stat(negative); err == nil && time.Since(st.ModTime()) < 15*time.Minute {
			return true, errors.New("sem miniatura")
		}
		return false, nil
	}
	if hit, err := cached(); hit {
		return dest, true, err
	}
	// Deduplicate a version before consuming one of the two generation slots.
	for {
		s.previewFlightMu.Lock()
		if s.previewFlights == nil {
			s.previewFlights = map[string]chan struct{}{}
		}
		done := s.previewFlights[key]
		if done == nil {
			done = make(chan struct{})
			s.previewFlights[key] = done
			s.previewFlightMu.Unlock()
			defer func() {
				s.previewFlightMu.Lock()
				delete(s.previewFlights, key)
				close(done)
				s.previewFlightMu.Unlock()
			}()
			break
		}
		s.previewFlightMu.Unlock()
		if background {
			return "", false, nil
		}
		select {
		case <-ctx.Done():
			return "", false, ctx.Err()
		case <-done:
		}
		if hit, err := cached(); hit {
			return dest, true, err
		}
	}
	s.previewOnce.Do(func() { s.previewSlot = make(chan struct{}, 2) })
	if background {
		if s.previewWaiters.Load() > 0 {
			return "", false, nil
		}
		select {
		case s.previewSlot <- struct{}{}:
		default:
			return "", false, nil
		}
		defer func() { <-s.previewSlot }()
		if s.previewWaiters.Load() > 0 || s.importQueued() {
			return "", false, nil
		}
	} else {
		s.previewWaiters.Add(1)
		select {
		case s.previewSlot <- struct{}{}:
			s.previewWaiters.Add(-1)
			defer func() { <-s.previewSlot }()
		case <-ctx.Done():
			s.previewWaiters.Add(-1)
			return "", false, ctx.Err()
		}
	}
	if hit, err := cached(); hit {
		return dest, true, err
	}
	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}
	s.mu.Lock()
	current := s.state.Files[file.ID]
	valid := current != nil && previewKey(current) == previewKey(&file) && (current.Status == StatusPending || current.Status == StatusError || current.Status == StatusQueued)
	s.mu.Unlock()
	if !valid || (file.Status != StatusPending && file.Status != StatusError && file.Status != StatusQueued) {
		return "", true, errors.New("arquivo indisponível")
	}
	source, err := safePath(s.input, file.Path)
	if err != nil {
		return "", true, err
	}
	if err = os.MkdirAll(cache, 0750); err != nil {
		return "", true, err
	}
	temp, err := os.CreateTemp(cache, ".preview-*")
	if err != nil {
		return "", true, err
	}
	name := temp.Name() + ".jpg"
	defer func() { _ = os.Remove(temp.Name()); _ = os.Remove(name) }()
	if err = temp.Close(); err != nil {
		return "", true, err
	}
	if err = os.Remove(temp.Name()); err != nil {
		return "", true, err
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err = s.generatePreview(ctx, file, source, name); err != nil {
		if parent.Err() == nil {
			s.previewTrimMu.Lock()
			if _, pathErr := safePath(s.input, filepath.Join("app", "previews", key+".missing")); pathErr == nil && s.previewNeeded(key) {
				_ = os.WriteFile(negative, nil, 0640)
			}
			s.previewTrimMu.Unlock()
		}
		return "", true, err
	}
	s.mu.Lock()
	current = s.state.Files[file.ID]
	valid = current != nil && previewKey(current) == previewKey(&file)
	s.mu.Unlock()
	if !valid {
		return "", true, errors.New("arquivo atualizado")
	}
	st, err := os.Stat(source)
	if err != nil || st.Size() != file.Size || !st.ModTime().Equal(file.Modified) || previewDependency(s.input, file.Path) != file.PreviewDependency {
		return "", true, errors.New("arquivo alterado")
	}
	s.previewTrimMu.Lock()
	if !s.previewNeeded(key) {
		s.previewTrimMu.Unlock()
		return "", true, errors.New("arquivo já importado")
	}
	if _, err = safePath(s.input, filepath.Join("app", "previews", key+".jpg")); err != nil {
		s.previewTrimMu.Unlock()
		return "", true, err
	}
	if background {
		st, statErr := os.Stat(name)
		limit := s.previewLimit
		if limit <= 0 {
			limit = 512 << 20
		}
		if statErr != nil || previewBytes(cache)+st.Size() > limit {
			s.previewTrimMu.Unlock()
			return "", true, errors.New("orçamento de miniaturas atingido")
		}
	}
	err = os.Rename(name, dest)
	s.previewTrimMu.Unlock()
	if err != nil {
		return "", true, err
	}
	if background {
		return dest, true, nil
	}
	s.trimPreviews(cache, dest)
	return dest, true, nil
}

func (s *Service) trimPreviews(cache, keep string) {
	s.previewTrimMu.Lock()
	defer s.previewTrimMu.Unlock()
	live := map[string]bool{}
	s.mu.Lock()
	for _, f := range s.state.Files {
		live[previewKey(f)] = true
		live[ownPreviewKey(f)] = true
	}
	s.mu.Unlock()
	type entry struct {
		path string
		size int64
		used time.Time
		live bool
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
			_ = os.Remove(path)
			continue
		}
		list = append(list, entry{path, st.Size(), st.ModTime(), live[strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))]})
		total += st.Size()
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].live != list[j].live {
			return !list[i].live
		}
		return list[i].used.Before(list[j].used)
	})
	limit := s.previewLimit
	if limit <= 0 {
		limit = 512 << 20
	}
	for _, e := range list {
		if total <= limit {
			break
		}
		if e.path != keep && (keep != "" || !e.live) {
			if os.Remove(e.path) == nil {
				total -= e.size
			}
		}
	}
}

func (s *Service) generatePreview(ctx context.Context, file File, source, dest string) error {
	var e error
	if classifier.Classify(source) == classifier.PhotoRAW {
		b, err := exec.CommandContext(ctx, "exiftool", "-b", "-PreviewImage", source).Output()
		if err == nil && len(b) > 0 {
			orientation, _ := exec.CommandContext(ctx, "exiftool", "-s3", "-Orientation#", source).Output()
			transforms := map[string]string{"2": "hflip,", "3": "hflip,vflip,", "4": "vflip,", "5": "transpose=1,hflip,", "6": "transpose=1,", "7": "transpose=1,vflip,", "8": "transpose=2,"}
			filter := transforms[strings.TrimSpace(string(orientation))] + "scale=480:320:force_original_aspect_ratio=decrease"
			cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-noautorotate", "-i", "pipe:0", "-frames:v", "1", "-threads", "1", "-vf", filter, "-y", dest)
			cmd.Stdin = bytes.NewReader(b)
			e = cmd.Run()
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
