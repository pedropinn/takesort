package orchestrator_test

import (
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pinn/takesort/internal/capturedate"
	"github.com/pinn/takesort/internal/classifier"
	"github.com/pinn/takesort/internal/cleanup"
	"github.com/pinn/takesort/internal/conflict"
	"github.com/pinn/takesort/internal/errsink"
	"github.com/pinn/takesort/internal/mover"
	"github.com/pinn/takesort/internal/orchestrator"
	"github.com/pinn/takesort/internal/proxy"
	"github.com/pinn/takesort/internal/trash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Adapter types to satisfy the orchestrator interfaces using the existing packages.

type classifierAdapter struct{}

func (classifierAdapter) Classify(filename string) classifier.FileType {
	return classifier.ClassifyInput(filename)
}

type validatorAdapter struct{}

func (validatorAdapter) ShouldReject(path string) (bool, string) {
	return errsink.ShouldRejectFile(path)
}

type moverAdapter struct{}

func (moverAdapter) MoveFile(src, destDir string) error {
	return mover.MoveFile(src, destDir)
}

type proxyAdapter struct{}

func (proxyAdapter) ProcessProxy(src, destDir string) error {
	return proxy.ProcessProxy(src, destDir)
}

type trashAdapter struct{}

func (trashAdapter) DeleteTrash(path string) error {
	return trash.DeleteTrash(path)
}

type conflictAdapter struct{}

func (conflictAdapter) HasConflict(destPath string) bool {
	return conflict.HasConflict(destPath)
}

func (conflictAdapter) MoveToConflicts(src, conflictsDir string) error {
	return conflict.MoveToConflicts(src, conflictsDir)
}

type errsinkAdapter struct{}

func (errsinkAdapter) MoveToErrors(src, errorsDir string) error {
	return errsink.MoveToErrors(src, errorsDir)
}

type dirCleanerAdapter struct{}

func (dirCleanerAdapter) CleanEmptyDirs(rootDir string, ignoreDirs []string) error {
	return cleanup.CleanEmptyDirs(rootDir, ignoreDirs)
}

// fakeEvents implements orchestrator.EventSource with a channel.
type fakeEvents struct {
	ch chan string
}

func (f *fakeEvents) Events() <-chan string {
	return f.ch
}

func newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir string) *orchestrator.Orchestrator {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	return orchestrator.New(orchestrator.Deps{
		Classifier:       classifierAdapter{},
		Validator:        validatorAdapter{},
		Mover:            moverAdapter{},
		Proxy:            proxyAdapter{},
		Trash:            trashAdapter{},
		Conflict:         conflictAdapter{},
		ErrorSink:        errsinkAdapter{},
		Watcher:          &fakeEvents{ch: make(chan string)},
		DirCleaner:       dirCleanerAdapter{},
		Logger:           logger,
		MediaDir:         mediaDir,
		WatchDir:         watchDir,
		ConflictDir:      conflictDir,
		ErrorsDir:        errorsDir,
		DebounceInterval: 10 * time.Millisecond,
		DebounceChecks:   1,
	})
}

func TestProcessFile_MP4ClassifiedAndMovedToDateFolder(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))

	srcFile := filepath.Join(watchDir, "clip.mp4")
	require.NoError(t, os.WriteFile(srcFile, []byte("video content"), 0o644))

	// Set a known mod time
	modTime := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(srcFile, modTime, modTime))

	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	err := orch.ProcessFile(srcFile)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(mediaDir, "2026", "2026-03-15", "clip.mp4"))
	assert.NoFileExists(t, srcFile)
}

func TestProcessFile_LRFRenamedAndMovedToProxy(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))

	srcFile := filepath.Join(watchDir, "DJI_0001.lrf")
	require.NoError(t, os.WriteFile(srcFile, []byte("proxy data"), 0o644))

	modTime := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(srcFile, modTime, modTime))

	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	err := orch.ProcessFile(srcFile)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(mediaDir, "2026", "2026-03-15", "proxy", "DJI_0001.mp4"))
	assert.NoFileExists(t, srcFile)
}

func TestProcessFile_THMDeletedAfterClassification(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))
	require.NoError(t, os.MkdirAll(mediaDir, 0o755))

	srcFile := filepath.Join(watchDir, "DJI_0001.thm")
	require.NoError(t, os.WriteFile(srcFile, []byte("thumbnail"), 0o644))

	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	err := orch.ProcessFile(srcFile)

	require.NoError(t, err)
	assert.NoFileExists(t, srcFile)
}

func TestProcessFile_UnknownExtensionDeleted(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))
	require.NoError(t, os.MkdirAll(mediaDir, 0o755))

	srcFile := filepath.Join(watchDir, "readme.xyz")
	require.NoError(t, os.WriteFile(srcFile, []byte("unknown"), 0o644))

	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	err := orch.ProcessFile(srcFile)

	require.NoError(t, err)
	assert.NoFileExists(t, srcFile)
	assert.NoFileExists(t, filepath.Join(errorsDir, "readme.xyz"))
}

// Unknown files are deleted, so every common photo/video format must be
// imported instead.
func TestProcessFile_CommonMediaImportedNotDeleted(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))
	modTime := time.Date(2026, 3, 15, 12, 0, 0, 0, capturedate.Location())
	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	for _, name := range []string{"CLIP.MOV", "IMG.HEIC", "PHOTO.CR3", "VID.INSV"} {
		src := filepath.Join(watchDir, name)
		require.NoError(t, os.WriteFile(src, []byte("media "+name), 0o644))
		require.NoError(t, os.Chtimes(src, modTime, modTime))
		require.NoError(t, orch.ProcessFile(src), name)
		assert.NoFileExists(t, src, name)
		var found bool
		_ = filepath.WalkDir(filepath.Join(mediaDir, "2026", "2026-03-15"), func(p string, d fs.DirEntry, err error) error {
			found = found || (err == nil && d.Name() == name)
			return nil
		})
		assert.True(t, found, "%s should be imported into the day folder", name)
	}
}

func TestProcessFile_ZeroSizeStillMovedToErrors(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))
	require.NoError(t, os.MkdirAll(mediaDir, 0o755))
	require.NoError(t, os.MkdirAll(errorsDir, 0o755))

	srcFile := filepath.Join(watchDir, "empty.mp4")
	require.NoError(t, os.WriteFile(srcFile, []byte{}, 0o644))

	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	err := orch.ProcessFile(srcFile)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(errorsDir, "empty.mp4"))
	assert.NoFileExists(t, srcFile)
}

func TestProcessFile_NoExtensionStillMovedToErrors(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))
	require.NoError(t, os.MkdirAll(mediaDir, 0o755))
	require.NoError(t, os.MkdirAll(errorsDir, 0o755))

	srcFile := filepath.Join(watchDir, "noext")
	require.NoError(t, os.WriteFile(srcFile, []byte("content"), 0o644))

	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	err := orch.ProcessFile(srcFile)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(errorsDir, "noext"))
	assert.NoFileExists(t, srcFile)
}

func TestProcessFile_DJIModTimeWinsOverFilenameDate(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))

	srcFile := filepath.Join(watchDir, "DJI_20260218094732_0004_D.MP4")
	require.NoError(t, os.WriteFile(srcFile, []byte("drone video"), 0o644))

	// Set ModTime to a different date than the filename date
	modTime := time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(srcFile, modTime, modTime))

	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	err := orch.ProcessFile(srcFile)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(mediaDir, "2026", "2026-03-22", "DJI_20260218094732_0004_D.MP4"))
	assert.NoFileExists(t, srcFile)
}

func TestProcessFile_NonDJIFileFallsBackToModTime(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))

	srcFile := filepath.Join(watchDir, "clip.mp4")
	require.NoError(t, os.WriteFile(srcFile, []byte("video content"), 0o644))

	modTime := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(srcFile, modTime, modTime))

	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	err := orch.ProcessFile(srcFile)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(mediaDir, "2026", "2026-03-15", "clip.mp4"))
	assert.NoFileExists(t, srcFile)
}

func TestProcessFile_DJIProxyFileRoutedByModtime(t *testing.T) {
	tmpDir := t.TempDir()
	watchDir := filepath.Join(tmpDir, "temp")
	mediaDir := filepath.Join(tmpDir, "media")
	conflictDir := filepath.Join(tmpDir, "temp", "conflicts")
	errorsDir := filepath.Join(tmpDir, "temp", "conflicts", "errors")
	require.NoError(t, os.MkdirAll(watchDir, 0o755))

	srcFile := filepath.Join(watchDir, "DJI_20260218094732_0004_D.LRF")
	require.NoError(t, os.WriteFile(srcFile, []byte("proxy data"), 0o644))

	// Set ModTime to a different date than the filename date
	modTime := time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(srcFile, modTime, modTime))

	orch := newTestOrchestrator(mediaDir, watchDir, conflictDir, errorsDir)
	err := orch.ProcessFile(srcFile)

	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(mediaDir, "2026", "2026-03-22", "proxy", "DJI_20260218094732_0004_D.mp4"))
	assert.NoFileExists(t, srcFile)
}

func TestCAMFormatsUseModtimeInAutomaticMode(t *testing.T) {
	for _, c := range []struct{ name, dest string }{
		{"CAM_20261119105342_0077_D.OSV", "CAM_20261119105342_0077_D.OSV"},
		{"CAM_20261119105342_0077_D.WAV", "CAM_20261119105342_0077_D.WAV"},
		{"CAM_20261119105342_0077_D.LRF", "proxy/CAM_20261119105342_0077_D.mp4"},
		{"CAM_20261119105342_0077_D.JPG", "CAM_20261119105342_0077_D.JPG"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			watch := filepath.Join(root, "in")
			media := filepath.Join(root, "media")
			conflicts := filepath.Join(watch, "conflicts")
			require.NoError(t, os.MkdirAll(watch, 0750))
			src := filepath.Join(watch, c.name)
			require.NoError(t, os.WriteFile(src, []byte("test CAM media"), 0640))
			// Noon in the resolver's zone keeps the expected day independent of TZ.
			wrong := time.Date(2026, 11, 30, 12, 0, 0, 0, capturedate.Location())
			require.NoError(t, os.Chtimes(src, wrong, wrong))
			orch := newTestOrchestrator(media, watch, conflicts, filepath.Join(conflicts, "errors"))
			require.NoError(t, orch.ProcessFile(src))
			assert.FileExists(t, filepath.Join(media, "2026", "2026-11-30", c.dest))
			assert.NoFileExists(t, src)
		})
	}
}

func TestSuccessiveImportsKeepProxyKindAcrossRestarts(t *testing.T) {
	root := t.TempDir()
	watch := filepath.Join(root, "in")
	media := filepath.Join(root, "media")
	require.NoError(t, os.MkdirAll(watch, 0750))
	day := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	importFile := func(name string) {
		t.Helper()
		src := filepath.Join(watch, name)
		require.NoError(t, os.WriteFile(src, []byte("content:"+name), 0640))
		require.NoError(t, os.Chtimes(src, day, day))
		// A new instance must use the persisted catalog, including the original proxy type.
		orch := newTestOrchestrator(media, watch, filepath.Join(watch, "conflicts"), filepath.Join(watch, "errors"))
		require.NoError(t, orch.ProcessFile(src))
	}
	importFile("sound.WAV")
	group := filepath.Join(media, "2026", "2026-01-01")
	assert.FileExists(t, filepath.Join(group, "sound.WAV"))
	importFile("clip.LRF")
	assert.FileExists(t, filepath.Join(group, "audio", "sound.WAV"))
	assert.FileExists(t, filepath.Join(group, "proxy", "clip.mp4"))
	importFile("p.JPG")
	assert.FileExists(t, filepath.Join(group, "videos", "proxy", "clip.mp4"))
	assert.NoFileExists(t, filepath.Join(group, "proxy", "clip.mp4"))
	assert.FileExists(t, filepath.Join(group, "photo", "p.JPG"))
	assert.FileExists(t, filepath.Join(group, "audio", "sound.WAV"))
}

func TestProcessFileNeverConsumesInternalAppFiles(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "temp")
	media := filepath.Join(root, "media")
	orch := newTestOrchestrator(media, input, filepath.Join(input, "conflicts"), filepath.Join(input, "errors"))
	for _, name := range []string{"app/state/layout.json", "app/previews/cache.JPG", "app/.hidden/data.bin"} {
		src := filepath.Join(input, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(src), 0750))
		require.NoError(t, os.WriteFile(src, []byte("keep"), 0640))
		require.NoError(t, orch.ProcessFile(src))
		assert.FileExists(t, src)
	}
}

func TestProcessFile_SonyCardProxyAndThumbnail(t *testing.T) {
	root := t.TempDir()
	watch := filepath.Join(root, "in")
	media := filepath.Join(root, "media")
	conflicts := filepath.Join(watch, "conflicts")
	sub := filepath.Join(watch, "card", "PRIVATE", "M4ROOT", "SUB")
	thumbs := filepath.Join(watch, "card", "PRIVATE", "M4ROOT", "THMBNL")
	require.NoError(t, os.MkdirAll(sub, 0750))
	require.NoError(t, os.MkdirAll(thumbs, 0750))
	proxyFile := filepath.Join(sub, "C0001S03.MP4")
	thumb := filepath.Join(thumbs, "C0001T01.JPG")
	day := time.Date(2026, 6, 7, 12, 0, 0, 0, capturedate.Location())
	for _, p := range []string{proxyFile, thumb} {
		require.NoError(t, os.WriteFile(p, []byte("sony"), 0640))
		require.NoError(t, os.Chtimes(p, day, day))
	}
	orch := newTestOrchestrator(media, watch, conflicts, filepath.Join(conflicts, "errors"))

	require.NoError(t, orch.ProcessFile(proxyFile))
	require.NoError(t, orch.ProcessFile(thumb))

	assert.FileExists(t, filepath.Join(media, "2026", "2026-06-07", "proxy", "C0001S03.mp4"))
	assert.NoFileExists(t, thumb)
}
