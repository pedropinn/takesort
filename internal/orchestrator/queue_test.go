package orchestrator_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pinn/takesort/internal/orchestrator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Each file needs about interval*checks to stabilize. Serial debouncing of ten
// files would take ten windows; the queue debounces them together.
func TestRun_DebouncesEventsConcurrently(t *testing.T) {
	watchDir, mediaDir, conflictDir, errorsDir := setupDirs(t)
	const files, interval, checks = 10, 50 * time.Millisecond, 4
	window := interval * (checks + 1)

	fe := &fakeEvents{ch: make(chan string, files)}
	orch := orchestrator.New(orchestrator.Deps{
		Classifier:       classifierAdapter{},
		Validator:        validatorAdapter{},
		Mover:            moverAdapter{},
		Proxy:            proxyAdapter{},
		Trash:            trashAdapter{},
		Conflict:         conflictAdapter{},
		ErrorSink:        errsinkAdapter{},
		Watcher:          fe,
		DirCleaner:       dirCleanerAdapter{},
		Logger:           slog.New(slog.NewJSONHandler(io.Discard, nil)),
		MediaDir:         mediaDir,
		WatchDir:         watchDir,
		ConflictDir:      conflictDir,
		ErrorsDir:        errorsDir,
		DebounceInterval: interval,
		DebounceChecks:   checks,
	})

	day := time.Date(2026, 5, 4, 12, 0, 0, 0, time.Local)
	var dests []string
	for i := range files {
		src := filepath.Join(watchDir, fmt.Sprintf("clip%02d.mp4", i))
		require.NoError(t, os.WriteFile(src, []byte("video"), 0o644))
		require.NoError(t, os.Chtimes(src, day, day))
		dests = append(dests, filepath.Join(mediaDir, "2026", "2026-05-04", filepath.Base(src)))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- orch.Run(ctx) }()
	for _, d := range dests {
		fe.ch <- filepath.Join(watchDir, filepath.Base(d))
	}

	deadline := time.Now().Add(files * window)
	for time.Now().Before(deadline) {
		all := true
		for _, d := range dests {
			if _, err := os.Stat(d); err != nil {
				all = false
				break
			}
		}
		if all {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	elapsed := time.Since(start)
	cancel()
	require.NoError(t, <-done)

	for _, d := range dests {
		assert.FileExists(t, d)
	}
	assert.Less(t, elapsed, 4*window, "debounce looks serial: %v", elapsed)
}
