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
	mux.Handle("/", http.FileServer(http.FS(static)))
	mux.HandleFunc("GET /api/files", s.handleFiles)
	mux.HandleFunc("POST /api/refresh", s.handleRefresh)
	mux.HandleFunc("POST /api/update", s.handleUpdate)
	mux.HandleFunc("POST /api/delete", s.handleDelete)
	mux.HandleFunc("POST /api/plan", s.planHandler(false))
	mux.HandleFunc("POST /api/import", s.planHandler(true))
	mux.HandleFunc("GET /api/preview/{id}", s.preview)
	mux.HandleFunc("GET /api/notifications", s.handleNotifications)
	mux.HandleFunc("POST /api/notifications/read", s.handleNotificationsRead)
	mux.HandleFunc("GET /api/import-progress", s.handleProgress)
	mux.HandleFunc("GET /api/import-progress/events", s.progressEvents)
	mux.HandleFunc("GET /api/import-progress/failures", s.handleProgressFailures)
	mux.HandleFunc("POST /api/import-progress/dismiss", s.handleProgressDismiss)
	// Diagnostic: every import error code with its user-facing description.
	mux.HandleFunc("GET /api/import-error-codes", func(w http.ResponseWriter, r *http.Request) { jsonReply(w, importerr.Catalog()) })
	return secureHeaders(mux)
}

// secureHeaders sets browser hardening headers and rejects cross-site or
// non-JSON state changes, since the UI has no login.
func secureHeaders(next http.Handler) http.Handler {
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
		next.ServeHTTP(w, r)
	})
}

func okReply(w http.ResponseWriter) { jsonReply(w, map[string]bool{"ok": true}) }

// handleFiles encodes under the lock for a consistent snapshot, but writes to
// the client after releasing it, so slow connections never stall the queue.
func (s *Service) handleFiles(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	b, err := json.Marshal(s.state)
	s.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(append(b, '\n'))
}

func (s *Service) handleRefresh(w http.ResponseWriter, r *http.Request) {
	mode := "all"
	if r.ContentLength != 0 {
		var q struct {
			Mode string `json:"mode"`
		}
		if err := decode(w, r, &q); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if q.Mode != "" {
			mode = q.Mode
		}
	}
	if mode != "new" && mode != "metadata" && mode != "all" {
		http.Error(w, "modo de atualização inválido", http.StatusBadRequest)
		return
	}
	if err := s.refreshMode(mode); err != nil {
		importHTTPError(w, err, http.StatusInternalServerError)
		return
	}
	okReply(w)
}

// updateRequest edits camera, date or association of several files at once.
type updateRequest struct {
	IDs         []string `json:"ids"`
	Camera      *string  `json:"camera"`
	Date        *string  `json:"date"`
	Association string   `json:"association"`
}

func (q *updateRequest) validate() error {
	if q.Camera != nil {
		*q.Camera = strings.TrimSpace(*q.Camera)
		if err := component(*q.Camera); err != nil {
			return err
		}
	}
	if q.Date != nil {
		if _, err := time.Parse("2006-01-02", *q.Date); err != nil {
			return errors.New("data inválida")
		}
	}
	if q.Association != "" && q.Association != "link" && q.Association != "unlink" {
		return errors.New("associação inválida")
	}
	return nil
}

func (s *Service) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var q updateRequest
	if err := decode(w, r, &q); err != nil {
		importHTTPError(w, err, http.StatusBadRequest)
		return
	}
	if err := q.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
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
		switch q.Association {
		case "link":
			f.AssociationCamera, f.Association, f.Detached = "", group, false
		case "unlink":
			f.AssociationCamera, f.Association, f.Detached = "", "", true
		}
	}
	s.identify()
	if err := s.save(); err != nil {
		importHTTPError(w, err, http.StatusInternalServerError)
		return
	}
	okReply(w)
}

func (s *Service) handleNotifications(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.state.Notifications
	if n == nil {
		n = []Notification{}
	}
	jsonReply(w, n)
}

func (s *Service) handleNotificationsRead(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.Notifications {
		s.state.Notifications[i].Read = true
	}
	if err := s.save(); err != nil {
		importHTTPError(w, err, http.StatusInternalServerError)
		return
	}
	okReply(w)
}

func (s *Service) handleProgress(w http.ResponseWriter, r *http.Request) {
	jsonReply(w, s.snapshotProgress())
}

func (s *Service) handleProgressFailures(w http.ResponseWriter, r *http.Request) {
	s.progressMu.Lock()
	failures := append([]FailureDetail{}, s.progressFailures...)
	s.progressMu.Unlock()
	jsonReply(w, failures)
}

func (s *Service) handleProgressDismiss(w http.ResponseWriter, r *http.Request) {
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
		importHTTPError(w, err, http.StatusInternalServerError)
		return
	}
	okReply(w)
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
			if err := checkConfirmedPlan(o, p); err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			s.queuePlan(o, p)
		}
		s.state.Options = o
		if e = s.save(); e != nil {
			importHTTPError(w, e, http.StatusInternalServerError)
			return
		}
		jsonReply(w, p)
	}
}

// checkConfirmedPlan rejects a confirmation when destinations or folder moves
// differ from what the user reviewed, or when the plan still has conflicts.
func checkConfirmedPlan(o Options, p []PlanItem) error {
	for _, item := range p {
		destination := item.Destination
		if item.Action == "delete" {
			destination = deleteDestination
		}
		revision, reviewed := o.Expected["layout:"+item.Group]
		if expected, ok := o.Expected[item.ID]; !ok || expected != destination || ((reviewed || len(item.Moves) > 0) && revision != item.LayoutRevision) {
			return errors.New("Os destinos mudaram. Revise novamente antes de confirmar.")
		}
	}
	for _, item := range p {
		if item.Error != "" {
			return errors.New("revise os conflitos antes de importar")
		}
	}
	return nil
}

// queuePlan records a confirmed plan and queues its files for import.
// Caller holds the state lock.
func (s *Service) queuePlan(o Options, p []PlanItem) {
	ids := []string{}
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
		f.Status = StatusQueued
		if auxiliaryKind(f.Kind) {
			f.Status = StatusPending
		} else {
			ids = append(ids, item.ID)
		}
		f.Error = ""
		f.ErrorDetails = nil
		f.ReviewRequired = false
	}
	s.state.CleanupArmed = true
	s.state.CleanupError = ""
	s.enrollProgress(ids)
}
