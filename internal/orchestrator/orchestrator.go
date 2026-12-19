package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"github.com/pinn/takesort/internal/appdata"
	"github.com/pinn/takesort/internal/importerr"
	"github.com/pinn/takesort/internal/layout"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/classifier"
	"github.com/pinn/takesort/internal/logmsg"
	"github.com/pinn/takesort/internal/safepath"
)

// FileClassifier classifies a file by its name.
type FileClassifier interface {
	Classify(filename string) classifier.FileType
}

// FileValidator checks whether a file should be rejected.
type FileValidator interface {
	ShouldReject(path string) (bool, string)
}

// FileMover moves a file to a destination directory.
type FileMover interface {
	MoveFile(src, destDir string) error
}

// ProxyProcessor renames and moves a proxy file.
type ProxyProcessor interface {
	ProcessProxy(src, destDir string) error
}

// TrashDeleter deletes a trash file.
type TrashDeleter interface {
	DeleteTrash(path string) error
}

// ConflictChecker detects and handles file name conflicts.
type ConflictChecker interface {
	HasConflict(destPath string) bool
	MoveToConflicts(src, conflictsDir string) error
}

// ErrorSink moves problematic files to the errors directory.
type ErrorSink interface {
	MoveToErrors(src, errorsDir string) error
}

// EventSource provides a channel of file paths to process.
type EventSource interface {
	Events() <-chan string
}

// DirCleaner removes empty directories from a root directory.
type DirCleaner interface {
	CleanEmptyDirs(rootDir string, ignoreDirs []string) error
}

// Deps holds all injected dependencies for the Orchestrator.
type Deps struct {
	Classifier       FileClassifier
	Validator        FileValidator
	Mover            FileMover
	Proxy            ProxyProcessor
	Trash            TrashDeleter
	Conflict         ConflictChecker
	ErrorSink        ErrorSink
	Watcher          EventSource
	DirCleaner       DirCleaner
	Logger           *slog.Logger
	StateDir         string
	MediaDir         string
	WatchDir         string
	ConflictDir      string
	ErrorsDir        string
	DebounceInterval time.Duration
	DebounceChecks   int
}

// Orchestrator coordinates the file processing pipeline.
type Orchestrator struct {
	layoutMu sync.Mutex
	deps     Deps
	store    *layout.Store
}

// New creates an Orchestrator with the provided dependencies.
func New(deps Deps) *Orchestrator {
	if deps.DebounceChecks == 0 {
		deps.DebounceChecks = 4
	}
	data := deps.StateDir
	if data == "" {
		data = appdata.State(deps.WatchDir)
	}
	// One catalog per process lets layout.Store reuse its in-memory copy.
	return &Orchestrator{deps: deps, store: layout.New(deps.MediaDir, deps.WatchDir, data)}
}

// ProcessFile runs the full pipeline for a single file. Failures are logged
// once, with structured error details.
func (o *Orchestrator) ProcessFile(path string) (result error) {
	if appdata.Contains(path, appdata.Root(o.deps.WatchDir)) {
		return nil
	}
	o.layoutMu.Lock()
	defer o.layoutMu.Unlock()
	defer func() {
		result = importerr.Wrap(importerr.UnexpectedError, result)
		if result != nil {
			o.deps.Logger.Error(logmsg.FileProcessFailed, "file", path, "errors", importerr.Details(result))
		}
	}()
	logger := o.deps.Logger.With("file", filepath.Base(path))

	ft, handled, err := o.triage(path, logger)
	if handled || err != nil {
		return err
	}
	logger = logger.With("type", ft)

	// Resolve date from metadata, filename or ModTime (see capturedate.Resolved).
	info, err := os.Stat(path)
	if err != nil {
		logger.Error(logmsg.FileStatFailed, "error", err)
		return o.deps.ErrorSink.MoveToErrors(path, o.deps.ErrorsDir)
	}
	date, source := capturedate.Resolve(context.Background(), path, info.ModTime())
	logger = logger.With("date", date.Format("2006-01-02"), "source", source)
	logger.Info(logmsg.FileDateResolved)

	t, err := o.destination(path, ft, date, logger)
	if err != nil {
		return err
	}
	if o.deps.Conflict.HasConflict(t.file) {
		logger.Warn(logmsg.FileConflictDetected, "dest", t.file)
		return o.deps.Conflict.MoveToConflicts(path, o.deps.ConflictDir)
	}
	return o.importFile(path, ft, t, logger)
}

// triage rejects, deletes or classifies a file. handled reports that the file
// was dealt with and needs no import.
func (o *Orchestrator) triage(path string, logger *slog.Logger) (ft classifier.FileType, handled bool, err error) {
	if safepath.IsSymlink(path) {
		logger.Warn(logmsg.FileSymlinkRejected)
		return ft, true, o.deps.ErrorSink.MoveToErrors(path, o.deps.ErrorsDir)
	}
	if reject, reason := o.deps.Validator.ShouldReject(path); reject {
		logger.Warn(logmsg.FileValidationFailed, "reason", reason)
		return ft, true, o.deps.ErrorSink.MoveToErrors(path, o.deps.ErrorsDir)
	}
	ft = o.deps.Classifier.Classify(path)
	logger.Info(logmsg.FileClassified, "type", ft)
	switch ft {
	case classifier.Unknown: // card leftovers (logs, sidecars); media is always classified
		logger.Info(logmsg.FileUnknownDeleting)
		return ft, true, o.deps.Trash.DeleteTrash(path)
	case classifier.Trash:
		logger.Info(logmsg.FileTrashDeleting)
		return ft, true, o.deps.Trash.DeleteTrash(path)
	}
	return ft, false, nil
}

// target is where a file will be published inside the media root.
type target struct {
	group   string         // YYYY/YYYY-MM-DD
	profile layout.Profile // day folder profile after this import
	dir     string         // absolute destination directory
	file    string         // absolute destination file
	rel     string         // file relative to the media root
}

// destination consults the layout catalog for the day folder of date.
func (o *Orchestrator) destination(path string, ft classifier.FileType, date time.Time, logger *slog.Logger) (target, error) {
	catalog := o.catalog()
	t := target{group: filepath.Join(date.Format("2006"), date.Format("2006-01-02"))}
	if err := catalog.Recover(); err != nil {
		return t, err
	}
	profile := layout.Profile{}
	profile.Include(ft)
	profile, _, err := catalog.Preview(t.group, profile, nil)
	if err != nil {
		return t, err
	}
	warnings, err := catalog.Warnings(t.group, nil)
	if err != nil {
		return t, err
	}
	for _, warning := range warnings {
		logger.Warn(warning.Technical, "code", warning.Code)
	}
	t.profile = profile
	t.dir = filepath.Join(o.deps.MediaDir, t.group, profile.Folder(ft))
	name := filepath.Base(path)
	if ft == classifier.Proxy {
		name = strings.TrimSuffix(name, filepath.Ext(name)) + ".mp4"
	}
	t.file = filepath.Join(t.dir, name)
	if t.rel, err = filepath.Rel(o.deps.MediaDir, t.file); err != nil {
		return t, err
	}
	return t, catalog.Validate(t.rel)
}

// importFile applies the day layout, journals the import and publishes the
// file. The catalog entry is registered only after a successful move; on
// failure the journal is recovered.
func (o *Orchestrator) importFile(path string, ft classifier.FileType, t target, logger *slog.Logger) (result error) {
	catalog := o.catalog()
	if err := catalog.Apply(t.group, t.profile, nil); err != nil {
		return err
	}
	entry := layout.Entry{ID: "auto:" + t.rel, Group: t.group, Path: t.rel, Kind: ft}
	if err := catalog.BeginImport(path, &entry); err != nil {
		return err
	}
	defer func() {
		if result == nil {
			result = catalog.RegisterVerified(entry)
		}
		if result != nil {
			result = errors.Join(result, catalog.Recover())
		}
	}()
	if ft == classifier.Proxy {
		logger.Info(logmsg.FileProxyProcessing, "dest", t.dir)
		return importerr.Wrap(importerr.PublishRename, o.deps.Proxy.ProcessProxy(path, t.dir))
	}
	logger.Info(logmsg.FileMoving, "dest", t.dir)
	return importerr.Wrap(importerr.CopyWrite, o.deps.Mover.MoveFile(path, t.dir))
}

// Run starts the orchestrator loop, consuming events until ctx is cancelled.
// It first scans for orphan files left over from previous runs, then enters
// the watcher event loop.
func (o *Orchestrator) Run(ctx context.Context) error {
	if err := o.catalog().Recover(); err != nil {
		return err
	}
	// Validate media dir access
	if _, err := os.Stat(o.deps.MediaDir); err != nil {
		o.deps.Logger.Error(logmsg.OrchestratorMediaDirInaccessible, "dir", o.deps.MediaDir, "error", err)
		return fmt.Errorf("FATAL: media dir inaccessible: %w", err)
	}

	o.deps.Logger.Info(logmsg.OrchestratorStarted,
		"media", o.deps.MediaDir,
		"watch", o.deps.WatchDir,
	)

	ignoreDirs := []string{o.deps.ConflictDir, appdata.Root(o.deps.WatchDir)}

	q := newQueue(ctx, o, ignoreDirs)
	go q.process()

	// Orphans left in the watch dir by previous runs are debounced together and
	// imported before new events are consumed.
	orphans, err := ScanExisting(o.deps.WatchDir, ignoreDirs, o.deps.Logger)
	if err != nil {
		o.deps.Logger.Error(logmsg.OrphanScanFailed, "error", err)
	} else if len(orphans) > 0 {
		o.deps.Logger.Info(logmsg.OrphanProcessingStarted, "count", len(orphans))
		for _, path := range orphans {
			q.add(path)
		}
		q.wait()
	}

	// Clean up any empty subdirectories left after orphan processing
	if err := o.deps.DirCleaner.CleanEmptyDirs(o.deps.WatchDir, ignoreDirs); err != nil {
		o.deps.Logger.Error(logmsg.CleanupAfterOrphansFailed, "error", err)
	}

	go o.removeEmptySinks(ctx)

	events := o.deps.Watcher.Events()
	for {
		select {
		case <-ctx.Done():
			o.deps.Logger.Info(logmsg.OrchestratorStopping)
			q.wait()
			return nil
		case path, ok := <-events:
			if !ok {
				q.wait()
				return nil
			}
			q.add(path)
		}
	}
}

// removeEmptySinks periodically removes the conflicts and errors directories
// once they are empty, so the inbox only shows them when they hold files.
func (o *Orchestrator) removeEmptySinks(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := os.Remove(o.deps.ErrorsDir); err == nil {
				o.deps.Logger.Info(logmsg.CleanupErrorsDirRemoved)
			}
			if err := os.Remove(o.deps.ConflictDir); err == nil {
				o.deps.Logger.Info(logmsg.CleanupConflictsDirRemoved)
			}
		}
	}
}

func (o *Orchestrator) catalog() *layout.Store { return o.store }
