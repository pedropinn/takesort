package orchestrator

import (
	"context"
	"errors"
	"sync"

	"github.com/pinn/takesort/internal/debounce"
	"github.com/pinn/takesort/internal/logmsg"
)

// queue debounces every detected path concurrently, so a card with many files
// waits roughly one stability window instead of one window per file, and the
// watcher channel never blocks behind a long debounce. Imports stay serial.
type queue struct {
	ctx    context.Context
	o      *Orchestrator
	ignore []string
	ready  chan string

	mu       sync.Mutex
	pending  map[string]bool
	inflight sync.WaitGroup
}

func newQueue(ctx context.Context, o *Orchestrator, ignore []string) *queue {
	return &queue{ctx: ctx, o: o, ignore: ignore, ready: make(chan string), pending: map[string]bool{}}
}

// add starts a debounce for path unless one is already pending.
func (q *queue) add(path string) {
	q.mu.Lock()
	if q.pending[path] {
		q.mu.Unlock()
		return
	}
	q.pending[path] = true
	q.inflight.Add(1)
	q.mu.Unlock()

	go func() {
		log := q.o.deps.Logger
		log.Debug(logmsg.DebounceStarted, "path", path)
		err := debounce.WaitForStability(q.ctx, path, q.o.deps.DebounceInterval, q.o.deps.DebounceChecks)
		switch {
		case errors.Is(err, debounce.ErrFileDisappeared):
			log.Warn(logmsg.DebounceFileDisappeared, "path", path)
		case err != nil && q.ctx.Err() == nil:
			log.Error(logmsg.DebounceFailed, "path", path, "error", err)
		case err == nil:
			log.Debug(logmsg.DebounceComplete, "path", path)
			select {
			case q.ready <- path:
				return // process() calls done
			case <-q.ctx.Done():
			}
		}
		q.done(path)
	}()
}

// process imports stable files one at a time until the context ends.
func (q *queue) process() {
	for {
		select {
		case <-q.ctx.Done():
			return
		case path := <-q.ready:
			if err := q.o.ProcessFile(path); err != nil {
				q.o.deps.Logger.Error(logmsg.FileProcessFailed, "path", path, "error", err)
			}
			if q.done(path) {
				// Clean up once the queue drains, not after every file.
				if err := q.o.deps.DirCleaner.CleanEmptyDirs(q.o.deps.WatchDir, q.ignore); err != nil {
					q.o.deps.Logger.Error(logmsg.CleanupAfterFileFailed, "error", err)
				}
			}
		}
	}
}

// done releases path and reports whether nothing else is pending.
func (q *queue) done(path string) bool {
	q.mu.Lock()
	delete(q.pending, path)
	idle := len(q.pending) == 0
	q.mu.Unlock()
	q.inflight.Done()
	return idle
}

// wait blocks until every pending path was imported or abandoned.
func (q *queue) wait() { q.inflight.Wait() }
