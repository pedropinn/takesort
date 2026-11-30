package web

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPreviewGenerationAndMoveCache(t *testing.T) {
	for _, status := range []string{"pending", "error", "queued", "moving", "missing", "unstable"} {
		t.Run(status, func(t *testing.T) {
			s := service(t)
			f := add(t, s, "photo.JPG")
			f.Status = status
			var jpg bytes.Buffer
			if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
				t.Fatal(err)
			}
			bin := t.TempDir()
			fixture := filepath.Join(bin, "fixture.jpg")
			if err := os.WriteFile(fixture, jpg.Bytes(), 0640); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(bin, "calls")
			script := "#!/bin/sh\nfor arg; do out=\"$arg\"; done\nprintf x >> \"$PREVIEW_CALLS\"\ncp \"$PREVIEW_FIXTURE\" \"$out\"\n"
			if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0750); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("PREVIEW_FIXTURE", fixture)
			t.Setenv("PREVIEW_CALLS", log)
			request := func() *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/preview/"+f.ID, nil))
				return w
			}
			w := request()
			if status == "moving" || status == "missing" || status == "unstable" {
				if w.Code != 404 {
					t.Fatal("generated preview for unavailable source", w.Code)
				}
				if _, err := os.Stat(log); !os.IsNotExist(err) {
					t.Fatal("generator ran", err)
				}
				return
			}
			if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), jpg.Bytes()) {
				t.Fatal(w.Code, w.Body.String())
			}
			if original, err := os.ReadFile(filepath.Join(s.input, f.Path)); err != nil || string(original) != "original media content" {
				t.Fatal("source changed", err)
			}
			reopened, err := Open(s.input, s.media, s.data, time.Second, 1)
			if err != nil {
				t.Fatal(err)
			}
			cached := httptest.NewRecorder()
			reopened.Handler().ServeHTTP(cached, httptest.NewRequest("GET", "/api/preview/"+f.ID+"?v="+previewKey(f), nil))
			if cached.Code != 200 || cached.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" {
				t.Fatal("cache lost across restart", cached.Code, cached.Header())
			}
			f.Status = "moving"
			if err := os.Remove(filepath.Join(s.input, f.Path)); err != nil {
				t.Fatal(err)
			}
			if w := request(); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), jpg.Bytes()) {
				t.Fatal("cached preview lost during move", w.Code)
			}
			if calls, err := os.ReadFile(log); err != nil || string(calls) != "x" {
				t.Fatal("cached request regenerated preview", string(calls), err)
			}
			f.Modified = f.Modified.Add(time.Second)
			if w := request(); w.Code != 404 {
				t.Fatal("stale cache used for modified file", w.Code)
			}
		})
	}
}

func TestPreviewRejectsSymlinks(t *testing.T) {
	for _, location := range []string{"source", "cache"} {
		t.Run(location, func(t *testing.T) {
			s := service(t)
			f := add(t, s, "photo.JPG")
			outside := filepath.Join(t.TempDir(), "secret.jpg")
			if err := os.WriteFile(outside, []byte("secret"), 0640); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(s.input, f.Path)
			if location == "source" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			} else {
				cache := filepath.Join(s.data, "previews")
				if err := os.MkdirAll(cache, 0750); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(cache, previewKey(f)+".jpg")
			}
			if err := os.Symlink(outside, path); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/preview/"+f.ID, nil))
			if w.Code != 404 || bytes.Contains(w.Body.Bytes(), []byte("secret")) {
				t.Fatal("followed symlink", w.Code, w.Body.String())
			}
		})
	}
}
