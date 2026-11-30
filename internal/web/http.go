package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/importerr"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed assets/*
var assets embed.FS
var previewMu sync.Mutex

func importHTTPError(w http.ResponseWriter, err error, status int) {
	details := importerr.Details(err)
	if len(details) > 0 {
		w.Header().Set("X-Import-Error-Code", string(details[0].Code))
	}
	http.Error(w, err.Error(), status)
}
func jsonReply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("JSON inválido")
	}
	return nil
}
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(assets, "assets")
	mux.HandleFunc("GET /api/import-progress/events", s.progressEvents)
	mux.HandleFunc("GET /api/import-error-codes", func(w http.ResponseWriter, r *http.Request) { jsonReply(w, importerr.Catalog()) })
	mux.HandleFunc("GET /api/import-progress/failures", func(w http.ResponseWriter, r *http.Request) {
		s.progressMu.Lock()
		failures := append([]FailureDetail{}, s.progressFailures...)
		s.progressMu.Unlock()
		jsonReply(w, failures)
	})
	mux.Handle("/", http.FileServer(http.FS(static)))
	mux.HandleFunc("GET /api/import-progress", func(w http.ResponseWriter, r *http.Request) {
		view := s.snapshotProgress()
		jsonReply(w, view)
	})
	mux.HandleFunc("POST /api/import-progress/dismiss", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if sessionActive(s.state.ImportSession) {
			http.Error(w, "Importação em andamento", http.StatusConflict)
			return
		}
		if s.state.ImportSession != nil {
			s.state.ImportSession.Dismissed = true
		}
		if err := s.save(); err != nil {
			importHTTPError(w, err, 500)
			return
		}
		jsonReply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/files", func(w http.ResponseWriter, r *http.Request) { s.mu.Lock(); defer s.mu.Unlock(); jsonReply(w, s.state) })
	mux.HandleFunc("GET /api/notifications", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		n := s.state.Notifications
		if n == nil {
			n = []Notification{}
		}
		jsonReply(w, n)
	})
	mux.HandleFunc("POST /api/notifications/read", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		for i := range s.state.Notifications {
			s.state.Notifications[i].Read = true
		}
		if e := s.save(); e != nil {
			importHTTPError(w, e, 500)
			return
		}
		jsonReply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
		if err := s.refresh(); err != nil {
			importHTTPError(w, err, http.StatusInternalServerError)
			return
		}
		previewMu.Lock()
		entries, err := os.ReadDir(filepath.Join(s.data, "previews"))
		if err == nil {
			for _, entry := range entries {
				if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".jpg") {
					err = os.Remove(filepath.Join(s.data, "previews", entry.Name()))
					if err != nil {
						break
					}
				}
			}
		}
		previewMu.Unlock()
		if err != nil && !os.IsNotExist(err) {
			importHTTPError(w, err, http.StatusInternalServerError)
			return
		}
		jsonReply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/update", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			IDs         []string `json:"ids"`
			Camera      *string  `json:"camera"`
			Date        *string  `json:"date"`
			Association string   `json:"association"`
		}
		if e := decode(w, r, &q); e != nil {
			importHTTPError(w, e, http.StatusBadRequest)
			return
		}
		if q.Camera != nil {
			*q.Camera = strings.TrimSpace(*q.Camera)
			if e := component(*q.Camera); e != nil {
				importHTTPError(w, e, http.StatusBadRequest)
				return
			}
		}
		if q.Date != nil {
			if _, e := time.Parse("2006-01-02", *q.Date); e != nil {
				http.Error(w, "data inválida", http.StatusBadRequest)
				return
			}
		}
		if q.Association != "" && q.Association != "link" && q.Association != "unlink" {
			http.Error(w, "associação inválida", http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, id := range q.IDs {
			f := s.state.Files[id]
			if f == nil || f.Status == "queued" || f.Status == "moving" || f.Status == "done" {
				http.Error(w, "arquivo indisponível", http.StatusConflict)
				return
			}
		}
		group := newID()
		for _, id := range q.IDs {
			f := s.state.Files[id]
			if q.Camera != nil {
				f.Manual = *q.Camera
			}
			if q.Date != nil {
				previous := f.CaptureTime
				if f.DateSource == dateModtime || f.DateSource == dateLegacy {
					previous = time.Time{}
				}
				f.CaptureTime = capturedate.Manual(*q.Date, previous, f.Path)
				f.Date = *q.Date
				f.DateSource = dateManual
			}
			if q.Association == "link" {
				f.AssociationCamera = ""
				f.Association = group
				f.Detached = false
			}
			if q.Association == "unlink" {
				f.AssociationCamera = ""
				f.Association = ""
				f.Detached = true
			}
		}
		s.identify()
		if e := s.save(); e != nil {
			importHTTPError(w, e, http.StatusInternalServerError)
			return
		}
		jsonReply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/plan", s.planHandler(false))
	mux.HandleFunc("POST /api/import", s.planHandler(true))
	mux.HandleFunc("GET /api/preview/{id}", s.preview)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "GET" && r.Method != "HEAD" {
			origin := r.Header.Get("Origin")
			if (origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host) || r.Header.Get("Sec-Fetch-Site") == "cross-site" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "origem ou conteúdo não permitido", http.StatusForbidden)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
func (s *Service) planHandler(confirm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var o Options
		if e := decode(w, r, &o); e != nil {
			importHTTPError(w, e, http.StatusBadRequest)
			return
		}
		if err := s.prepareDates(r.Context(), o.IDs); err != nil {
			importHTTPError(w, err, http.StatusConflict)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p, e := s.plan(o)
		if e != nil {
			importHTTPError(w, e, http.StatusBadRequest)
			return
		}
		if confirm {
			for _, item := range p {
				destination := item.Destination
				if item.Action == "delete" {
					destination = "DELETE"
				}
				if expected, ok := o.Expected[item.ID]; !ok || expected != destination {
					http.Error(w, "Os destinos mudaram. Revise novamente antes de confirmar.", http.StatusConflict)
					return
				}
			}
			for _, item := range p {
				if item.Error != "" {
					http.Error(w, "revise os conflitos antes de importar", http.StatusConflict)
					return
				}
			}
			for _, item := range p {
				f := s.state.Files[item.ID]
				f.Destination = item.Destination
				if item.Action == "delete" {
					f.Destination = "DELETE"
				}
				f.Status = "queued"
				f.Error = ""
			}
			ids := []string{}
			for _, item := range p {
				ids = append(ids, item.ID)
			}
			s.enrollProgress(ids)
		}
		s.state.Options = o
		if e = s.save(); e != nil {
			importHTTPError(w, e, http.StatusInternalServerError)
			return
		}
		jsonReply(w, p)
	}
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
	source, e := safePath(s.input, file.Path)
	if e != nil {
		http.Error(w, "preview indisponível", http.StatusNotFound)
		return
	}
	// Only one generator runs at once, with a short request deadline.
	previewMu.Lock()
	defer previewMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	cache := filepath.Join(s.data, "previews")
	if e = os.MkdirAll(cache, 0750); e != nil {
		importHTTPError(w, e, http.StatusInternalServerError)
		return
	}
	dest := filepath.Join(cache, fmt.Sprintf("%s-%d.jpg", file.ID, file.Modified.UnixNano()))
	if _, err := safePath(s.data, filepath.Join("previews", filepath.Base(dest))); err != nil {
		http.Error(w, "miniatura indisponível", http.StatusNotFound)
		return
	}
	if _, e = os.Stat(dest); os.IsNotExist(e) {
		// A file may have entered the move queue while this request waited.
		s.mu.Lock()
		current := s.state.Files[file.ID]
		canGenerate := current != nil && current.Modified.Equal(file.Modified) && (current.Status == "pending" || current.Status == "error" || current.Status == "queued")
		s.mu.Unlock()
		if !canGenerate {
			http.Error(w, "miniatura indisponível", http.StatusNotFound)
			return
		}
		entries, _ := os.ReadDir(cache)
		if len(entries) >= 256 {
			for _, entry := range entries {
				_ = os.Remove(filepath.Join(cache, entry.Name()))
			}
		}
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
		if e != nil {
			_ = os.Remove(dest)
			http.Error(w, "miniatura indisponível", http.StatusNotFound)
			return
		}
	}
	http.ServeFile(w, r, dest)
}
