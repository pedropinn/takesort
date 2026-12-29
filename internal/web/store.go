// Package web provides the review queue independently of the automatic watcher.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/pinn/takesort/internal/appdata"
	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/fsutil"
	"github.com/pinn/takesort/internal/importerr"
	"github.com/pinn/takesort/internal/layout"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type File struct {
	SonyXML            string             `json:"sonyXML,omitempty"`
	SonyOriginal       string             `json:"sonyOriginal,omitempty"`
	ReviewRequired     bool               `json:"reviewRequired,omitempty"`
	ConfirmedDate      string             `json:"confirmedDate,omitempty"`
	MetadataEdit       *DateEdit          `json:"metadataEdit,omitempty"`
	ConfirmedMoves     string             `json:"confirmedMoves,omitempty"`
	LayoutGroup        string             `json:"layoutGroup,omitempty"`
	LayoutProfile      layout.Profile     `json:"layoutProfile,omitempty"`
	PreviewPairVersion string             `json:"previewPairVersion,omitempty"`
	PreviewSourceID    string             `json:"previewSourceId,omitempty"`
	PreviewSharedKey   string             `json:"previewSharedKey,omitempty"`
	PreviewKey         string             `json:"previewKey"`
	PreviewDependency  string             `json:"previewDependency,omitempty"`
	MetadataAttempts   int                `json:"metadataAttempts"`
	MetadataNext       time.Time          `json:"metadataNext,omitempty"`
	MetadataErrors     []importerr.Detail `json:"metadataErrors,omitempty"`
	MetadataVersion    uint64             `json:"metadataVersion"`
	MetadataCycle      uint64             `json:"metadataCycle"`
	PreviewGeneration  uint64             `json:"previewGeneration"`

	ErrorDetails      []importerr.Detail `json:"errorDetails,omitempty"`
	WarningDetails    []importerr.Detail `json:"warningDetails,omitempty"`
	CaptureTime       time.Time          `json:"captureTime,omitempty"`
	DoneAt            time.Time          `json:"doneAt,omitempty"`
	DateRead          bool               `json:"dateRead"`
	OutputDigest      string             `json:"outputDigest,omitempty"`
	MetadataWarning   string             `json:"metadataWarning,omitempty"`
	Attempt           *MoveAttempt       `json:"moveAttempt,omitempty"`
	AssociationCamera string             `json:"associationCamera"`
	ID                string             `json:"id"`
	Path              string             `json:"path"`
	Size              int64              `json:"size"`
	Modified          time.Time          `json:"modified"`
	FirstSeen         time.Time          `json:"firstSeen"`
	Date              string             `json:"date"`
	DateSource        string             `json:"dateSource"`
	Kind              string             `json:"kind"`
	Model             string             `json:"model"`
	Manual            string             `json:"manual"`
	Camera            string             `json:"camera"`
	CameraSource      string             `json:"cameraSource"`
	Association       string             `json:"association"`
	Detached          bool               `json:"detached"`
	MetadataRead      bool               `json:"metadataRead"`
	Conflict          bool               `json:"conflict"`
	Status            Status             `json:"status"`
	Error             string             `json:"error"`
	Destination       string             `json:"destination"`
	Digest            string             `json:"digest,omitempty"`
}
type CustomOptions struct {
	MergeDays       bool   `json:"mergeDays"`
	ExactDays       bool   `json:"exactDays"`
	SeparateCameras bool   `json:"separateCameras"`
	Description     string `json:"description"`
}
type Options struct {
	Custom       *CustomOptions    `json:"custom,omitempty"`
	Expected     map[string]string `json:"expected"`
	IDs          []string          `json:"ids"`
	Dates        map[string]string `json:"dates"`
	Descriptions map[string]string `json:"descriptions"`
	Subfolder    string            `json:"subfolder"`
	Layout       string            `json:"layout"`
}
type Notification struct {
	Details []importerr.Detail `json:"details,omitempty"`
	ID      string             `json:"id"`
	File    string             `json:"file"`
	Message string             `json:"message"`
	Created time.Time          `json:"created"`
	Read    bool               `json:"read"`
}
type State struct {
	CleanupArmed     bool             `json:"cleanupArmed,omitempty"`
	CleanupError     string           `json:"cleanupError,omitempty"`
	DateEditSequence uint64           `json:"dateEditSequence"`
	MetadataCycle    uint64           `json:"metadataCycle"`
	ImportSession    *ImportSession   `json:"importSession,omitempty"`
	Notifications    []Notification   `json:"notifications"`
	Files            map[string]*File `json:"files"`
	Options          Options          `json:"options"`
}
type observation struct {
	Size     int64
	Modified time.Time
	Count    int
}
type Service struct {
	writeDate          func(context.Context, string, string, time.Time) error
	hashFile           func(context.Context, string) (string, error)
	layout             *layout.Store
	previewFlightMu    sync.Mutex
	previewFlights     map[string]chan struct{}
	previewTrimMu      sync.Mutex
	previewOnce        sync.Once
	previewSlot        chan struct{}
	previewWaiters     atomic.Int64
	previewWake        chan struct{}
	metadataWake       chan struct{}
	metadataMu         sync.Mutex
	refreshMu          sync.Mutex
	lastFullRefresh    time.Time
	previewLimit       int64
	doneRetention      time.Duration
	hubRunning         bool
	progressMu         sync.Mutex
	progressCounter    *atomic.Int64
	progressRevision   atomic.Uint64
	progressFailures   []FailureDetail
	hubMu              sync.Mutex
	hubClients         map[chan []byte]bool
	progressView       ImportProgress
	ctx                context.Context
	link               func(string, string) error
	renameNoReplace    func(string, string) error
	lastState          []byte
	mu                 sync.Mutex
	state              State
	input, media, data string
	previews           string
	observations       map[string]observation
	interval           time.Duration
	checks             int
	now                func() time.Time
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// Open starts a review queue rooted at input, publishing to media and keeping
// its state in data. Zero Settings fields select the defaults.
func Open(input, media, data string, interval time.Duration, checks int, settings Settings) (*Service, error) {
	s := &Service{previewWake: make(chan struct{}, 1), metadataWake: make(chan struct{}, 1), input: input, media: media, data: data, interval: interval, checks: checks, observations: map[string]observation{}, now: time.Now}
	s.previewLimit = settings.PreviewCacheBytes
	if s.previewLimit <= 0 {
		s.previewLimit = DefaultPreviewCacheBytes
	}
	s.doneRetention = settings.DoneRetention
	if s.doneRetention == 0 {
		s.doneRetention = DefaultDoneRetention
	}
	if err := s.resolveRoots(); err != nil {
		return nil, err
	}
	s.layout = layout.New(s.media, s.input, s.data)
	if err := s.layout.Recover(); err != nil {
		return nil, err
	}
	existing, err := s.loadState()
	if err != nil {
		return nil, err
	}
	s.resumeState()
	if existing {
		if err := s.migrateDates(); err != nil {
			return nil, err
		}
	}
	if err := s.cleanupPreviews(); err != nil {
		slog.Warn("preview cleanup", "error", err)
	}
	return s, nil
}

// resolveRoots makes input, media and state absolute and symlink-free, creates
// them, and rejects overlaps that would let imports consume application data.
func (s *Service) resolveRoots() error {
	for _, p := range []*string{&s.input, &s.media} {
		absolute, err := filepath.Abs(*p)
		if err != nil {
			return err
		}
		if err = os.MkdirAll(absolute, 0750); err != nil {
			return err
		}
		if *p, err = filepath.EvalSymlinks(absolute); err != nil {
			return err
		}
	}
	if err := appdata.Check(s.input); err != nil {
		return err
	}
	if s.data == "" {
		s.data = appdata.State(s.input)
	}
	var err error
	if s.data, err = filepath.Abs(s.data); err != nil {
		return err
	}
	// Validate before creating the state dir, and again once links are resolved.
	if err = appdata.Validate(s.media, s.input, s.data); err != nil {
		return err
	}
	if err = os.MkdirAll(s.data, 0750); err != nil {
		return err
	}
	if s.data, err = filepath.EvalSymlinks(s.data); err != nil {
		return err
	}
	if err = appdata.Validate(s.media, s.input, s.data); err != nil {
		return err
	}
	if s.previews, err = safePath(s.input, filepath.Join("app", "previews")); err != nil {
		return err
	}
	return os.MkdirAll(s.previews, 0750)
}

// loadState reads state.json and reports whether one existed.
func (s *Service) loadState() (bool, error) {
	s.state.Files = map[string]*File{}
	b, err := os.ReadFile(filepath.Join(s.data, "state.json"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err = json.Unmarshal(b, &s.state); err != nil {
		return false, err
	}
	if s.state.Files == nil {
		s.state.Files = map[string]*File{}
	}
	return true, nil
}

// resumeState re-queues manual date edits from older records, re-enrolls
// pending metadata reads and restores the progress of interrupted imports.
func (s *Service) resumeState() {
	for id, f := range s.state.Files {
		// Older versions imported proxies; release the ones still waiting.
		if f.Kind == "proxy" && f.Status == StatusQueued {
			f.Status, f.Destination = StatusPending, ""
			if s.state.ImportSession != nil {
				delete(s.state.ImportSession.Entries, id)
			}
		}
		if f.Kind != "proxy" && f.DateSource == dateManual && f.MetadataEdit == nil && capturedate.Writable(f.Path) && (f.Status == StatusPending || f.Status == StatusError || f.Status == StatusQueued) {
			target := f.CaptureTime
			if target.IsZero() {
				target = capturedate.Manual(f.Date, f.Modified.In(capturedate.Location()), f.Path)
			}
			s.state.DateEditSequence++
			f.MetadataEdit = &DateEdit{Version: 1, Target: target, Status: EditQueued, Sequence: s.state.DateEditSequence}
		}
		if metadataPending(f) && f.MetadataCycle == 0 {
			s.enrollMetadata(f)
		}
	}
	active := []string{}
	for id, f := range s.state.Files {
		if f.Status == StatusQueued || f.Status == StatusMoving {
			active = append(active, id)
		}
	}
	if s.state.ImportSession == nil {
		s.enrollProgress(active)
	}
	s.refreshProgress()
	for _, id := range active {
		if s.state.Files[id].Status == StatusMoving {
			s.progressView.Current = CurrentProgress{ID: id, Path: s.state.Files[id].Path, Stage: "recovering"}
			break
		}
	}
}

// migrateDates recalculates automatic dates of reviewable files under the
// current rules and persists the result.
func (s *Service) migrateDates() error {
	changed := 0
	for _, f := range s.state.Files {
		before := f.Date
		refreshDate(f)
		if f.Date != before {
			changed++
		}
	}
	s.identify()
	if err := s.save(); err != nil {
		return err
	}
	if changed > 0 {
		slog.Info("pending CAM dates recalculated", "count", changed)
	}
	return nil
}

// safePath rejects symlinks in every existing component, including parents.
func safePath(root, relative string) (string, error) {
	if filepath.IsAbs(relative) {
		return "", errors.New("caminho absoluto não permitido")
	}
	p := filepath.Join(root, relative)
	if !fsutil.Within(p, root) {
		return "", errors.New("caminho fora da raiz")
	}
	r, _ := filepath.Rel(root, p)
	cur := root
	for _, part := range strings.Split(r, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		st, e := os.Lstat(cur)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return "", e
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("link simbólico não permitido")
		}
	}
	return p, nil
}
func (s *Service) save() (result error) {
	defer func() { result = importerr.Wrap(importerr.StatePersist, result) }()
	s.sharePreviews()
	for _, f := range s.state.Files {
		f.PreviewKey = previewKey(f)
	}
	b, e := json.Marshal(s.state)
	if e != nil {
		return e
	}
	if bytes.Equal(b, s.lastState) {
		return nil
	}
	f, e := os.CreateTemp(s.data, "state-*")
	if e != nil {
		return e
	}
	name := f.Name()
	defer func() { _ = os.Remove(name) }()
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if e = os.Rename(name, filepath.Join(s.data, "state.json")); e != nil {
		return e
	}
	d, e := os.Open(s.data)
	if e != nil {
		return e
	}
	defer func() { _ = d.Close() }()
	if e = d.Sync(); e != nil {
		return e
	}
	s.refreshProgress()
	s.wakeWorkers()
	s.lastState = b
	return nil
}
func component(v string) error {
	if strings.TrimSpace(v) != v || v == "." || v == ".." || strings.ContainsAny(v, "/\\\x00") {
		return fmt.Errorf("nome inválido: %q", v)
	}
	return nil
}
