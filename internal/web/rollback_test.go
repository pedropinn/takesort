package web

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCopyRollbackOnFailure(t *testing.T) {
	for _, mode := range []string{"cancel", "publish", "collision", "success"} {
		t.Run(mode, func(t *testing.T) {
			s := service(t)
			f := add(t, s, "movie.OSV")
			f.Status = "queued"
			f.Destination = "day/movie.OSV"
			src := filepath.Join(s.input, f.Path)
			dst := filepath.Join(s.media, f.Destination)
			temp := filepath.Join(filepath.Dir(dst), ".takesort-"+f.ID)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.ctx = ctx
			s.renameNoReplace = func(a, b string) error {
				if mode == "cancel" {
					cancel()
				}
				return syscall.ENOSYS
			}
			s.link = func(a, b string) error {
				if a != src {
					if mode == "publish" {
						return syscall.EACCES
					}
					if mode == "collision" {
						if e := os.WriteFile(dst, []byte("other"), 0640); e != nil {
							t.Fatal(e)
						}
						return syscall.EEXIST
					}
				}
				return syscall.EPERM
			}
			runWork(t, s)
			got := s.state.Files[f.ID]
			if mode == "success" {
				if got.Status != "done" || got.Attempt != nil {
					t.Fatal(got)
				}
				if _, e := os.Stat(src); !os.IsNotExist(e) {
					t.Fatal("source remains", e)
				}
			} else {
				if got.Status != "error" {
					t.Fatal(got)
				}
				if b, e := os.ReadFile(src); e != nil || string(b) != "original media content" {
					t.Fatal("source changed", e)
				}
				if mode == "collision" {
					if b, e := os.ReadFile(dst); e != nil || string(b) != "other" {
						t.Fatal("preexisting destination changed", e)
					}
				} else if _, e := os.Stat(dst); !os.IsNotExist(e) {
					t.Fatal("destination remains", e)
				}
				runWork(t, s)
				if s.state.Files[f.ID].Status != "error" {
					t.Fatal("automatic retry")
				}
			}
			if _, e := os.Stat(temp); !os.IsNotExist(e) {
				t.Fatal("temporary remains", e)
			}
		})
	}
}

func TestRestartRollsBackOwnedCopies(t *testing.T) {
	for _, removedSource := range []bool{false, true} {
		t.Run(map[bool]string{false: "rollback", true: "finalize"}[removedSource], func(t *testing.T) {
			s := service(t)
			f := add(t, s, "movie.OSV")
			src := filepath.Join(s.input, f.Path)
			f.Digest, _ = digest(src)
			f.Status = "moving"
			f.Destination = "movie.OSV"
			f.Attempt = &MoveAttempt{Files: map[string]string{}}
			dst := filepath.Join(s.media, f.Destination)
			if e := copyExclusiveContext(context.Background(), src, dst, f, nil); e != nil {
				t.Fatal(e)
			}
			if e := s.own(f, dst); e != nil {
				t.Fatal(e)
			}
			if removedSource {
				if e := os.Remove(src); e != nil {
					t.Fatal(e)
				}
			}
			loaded, e := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
			if e != nil {
				t.Fatal(e)
			}
			runWork(t, loaded)
			got := loaded.state.Files[f.ID]
			if removedSource {
				if got.Status != "done" {
					t.Fatal(got)
				}
				if _, e := os.Stat(dst); e != nil {
					t.Fatal(e)
				}
			} else {
				if got.Status != "error" || got.Attempt != nil {
					t.Fatal(got)
				}
				if _, e := os.Stat(dst); !os.IsNotExist(e) {
					t.Fatal("copy remains", e)
				}
			}
		})
	}
}

func TestRollbackPreservesReplacementAndReportsPath(t *testing.T) {
	s := service(t)
	f := add(t, s, "movie.OSV")
	src := filepath.Join(s.input, f.Path)
	f.Digest, _ = digest(src)
	f.Destination = "movie.OSV"
	f.Attempt = &MoveAttempt{Files: map[string]string{}}
	dst := filepath.Join(s.media, f.Destination)
	if e := copyExclusiveContext(context.Background(), src, dst, f, nil); e != nil {
		t.Fatal(e)
	}
	if e := s.own(f, dst); e != nil {
		t.Fatal(e)
	}
	other := filepath.Join(s.media, "replacement")
	if e := os.WriteFile(other, []byte("other"), 0640); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(other, dst); e != nil {
		t.Fatal(e)
	}
	e := s.rollback(f)
	if e == nil || !strings.Contains(e.Error(), dst) {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(dst); e != nil || string(b) != "other" {
		t.Fatal("replacement deleted", e)
	}
}

func TestExclusiveCopyCleansUpCreationFailures(t *testing.T) {
	s := service(t)
	f := add(t, s, "movie.OSV")
	src := filepath.Join(s.input, f.Path)
	dst := filepath.Join(s.media, "partial")
	e := copyExclusiveContext(context.Background(), src, dst, f, func() error { return syscall.ENOSPC })
	if !errors.Is(e, syscall.ENOSPC) {
		t.Fatal(e)
	}
	if _, e := os.Stat(dst); !os.IsNotExist(e) {
		t.Fatal("partial remains", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	e = copyExclusiveContext(ctx, src, dst, f, func() error { cancel(); return nil })
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e := os.Stat(dst); !os.IsNotExist(e) {
		t.Fatal("cancelled copy remains", e)
	}
}
