package web

import (
	"embed"
	"encoding/json"
	"errors"
	"github.com/pinn/takesort/internal/importerr"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"
)

//go:embed assets/*
var assets embed.FS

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
	mux.HandleFunc("GET /api/files", func(w http.ResponseWriter, r *http.Request) {
		// Encode under the lock for a consistent snapshot, but write to the
		// client after releasing it, so slow connections never stall the queue.
		s.mu.Lock()
		b, err := json.Marshal(s.state)
		s.mu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(append(b, '\n'))
	})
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
		mode := "all"
		if r.ContentLength != 0 {
			var q struct {
				Mode string `json:"mode"`
			}
			if err := decode(w, r, &q); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if q.Mode != "" {
				mode = q.Mode
			}
		}
		if mode != "new" && mode != "metadata" && mode != "all" {
			http.Error(w, "modo de atualização inválido", 400)
			return
		}
		if err := s.refreshMode(mode); err != nil {
			importHTTPError(w, err, 500)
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
			if f == nil || f.Status == StatusMoving || f.Status == StatusDone || f.Status == StatusQueued && (q.Camera != nil || q.Association != "") {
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
				s.enqueueDate(f, *q.Date)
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
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; frame-ancestors 'none'")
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
		if err := s.layout.Recover(); err != nil {
			importHTTPError(w, err, http.StatusConflict)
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
					destination = deleteDestination
				}
				revision, reviewed := o.Expected["layout:"+item.Group]
				if expected, ok := o.Expected[item.ID]; !ok || expected != destination || ((reviewed || len(item.Moves) > 0) && revision != item.LayoutRevision) {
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
				if day := o.Dates[item.ID]; day != "" {
					s.enqueueDate(f, day)
				}
				f.ConfirmedDate = f.Date
				f.ConfirmedMoves = item.LayoutRevision
				f.LayoutGroup = item.Group
				f.LayoutProfile = item.Profile
				f.Destination = item.Destination
				if item.Action == "delete" {
					f.Destination = deleteDestination
				}
				if f.Kind == "trash" {
					f.Status = StatusPending
				} else {
					f.Status = StatusQueued
				}
				f.Error = ""
				f.ErrorDetails = nil
				f.ReviewRequired = false
			}
			ids := []string{}
			for _, item := range p {
				if s.state.Files[item.ID].Kind != "trash" {
					ids = append(ids, item.ID)
				}
			}
			s.state.CleanupArmed = true
			s.state.CleanupError = ""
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
