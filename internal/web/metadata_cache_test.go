package web

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMetadataRetryAndPersistence(t *testing.T) {
	s := service(t)
	f := add(t, s, "camera.JPG")
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	script := "#!/bin/sh\nprintf x >> '" + calls + "'\nexit 1\n"
	os.WriteFile(filepath.Join(bin, "exiftool"), []byte(script), 0750)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	now := time.Now()
	s.now = func() time.Time { return now }
	s.metadataOne(context.Background())
	if f.MetadataAttempts != 1 || f.MetadataRead {
		t.Fatal(f)
	}
	reopened, e := Open(s.input, s.media, s.data, time.Second, 1)
	if e != nil {
		t.Fatal(e)
	}
	reopened.now = func() time.Time { return now.Add(3 * time.Second) }
	reopened.metadataOne(context.Background())
	got := reopened.state.Files[f.ID]
	if got.MetadataAttempts != 2 || !got.MetadataRead || len(got.MetadataErrors) == 0 {
		t.Fatal(got)
	}
	reopened.metadataOne(context.Background())
	data, _ := os.ReadFile(calls)
	if string(data) != "xx" {
		t.Fatal(string(data))
	}
}
func TestUnifiedMetadataAndRefreshModes(t *testing.T) {
	s := service(t)
	f := add(t, s, "photo.JPG")
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	script := "#!/bin/sh\nprintf x >> '" + calls + "'\nprintf '%s' '[{\"IFD0:Model\":\"ZV-E10\",\"ExifIFD:DateTimeOriginal\":\"2024:02:03 12:34:56\"}]'\n"
	os.WriteFile(filepath.Join(bin, "exiftool"), []byte(script), 0750)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	s.metadataOne(context.Background())
	if f.Model != "ZV-E10" || f.Date != "2024-02-03" {
		t.Fatal(f)
	}
	data, _ := os.ReadFile(calls)
	if string(data) != "x" {
		t.Fatal("multiple processes", string(data))
	}
	key := f.PreviewKey
	if e := s.refreshMode("new"); e != nil {
		t.Fatal(e)
	}
	if !f.MetadataRead || f.PreviewKey != key {
		t.Fatal("new invalidated cache")
	}
	s.refreshMode("metadata")
	if f.MetadataRead || f.Model != "ZV-E10" || f.PreviewKey != key {
		t.Fatal("metadata mode erased known model or preview")
	}
	s.metadataOne(context.Background())
	s.refreshMode("all")
	if f.PreviewKey == key {
		t.Fatal("all failed to invalidate previews")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/refresh", strings.NewReader(`{"mode":"invalid"}`))
	r.Header.Set("Content-Type", "application/json")
	s.Handler().ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}
func TestPreviewBudgetDoesNotClearAll(t *testing.T) {
	s := service(t)
	cache := filepath.Join(s.data, "previews")
	os.MkdirAll(cache, 0750)
	a := filepath.Join(cache, "a.jpg")
	b := filepath.Join(cache, "b.jpg")
	c := filepath.Join(cache, "c.jpg")
	for _, path := range []string{a, b, c} {
		os.WriteFile(path, []byte("12345"), 0640)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(a, old, old)
	s.previewLimit = 10
	s.trimPreviews(cache, c)
	if _, e := os.Stat(a); !os.IsNotExist(e) {
		t.Fatal("oldest retained")
	}
	for _, path := range []string{b, c} {
		if _, e := os.Stat(path); e != nil {
			t.Fatal("cleared valid cache", e)
		}
	}
}

func TestUnavailablePreviewCachedAcrossRestart(t *testing.T) {
	s := service(t)
	f := add(t, s, "bad.JPG")
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls")
	os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte("#!/bin/sh\nprintf x >> '"+calls+"'\nexit 1\n"), 0750)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	request := func(service *Service) {
		w := httptest.NewRecorder()
		service.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/preview/"+f.ID, nil))
		if w.Code != 404 {
			t.Fatal(w.Code)
		}
	}
	request(s)
	request(s)
	reopened, err := Open(s.input, s.media, s.data, time.Second, 1)
	if err != nil {
		t.Fatal(err)
	}
	request(reopened)
	data, _ := os.ReadFile(calls)
	if string(data) != "x" {
		t.Fatal("repeated unavailable generation", string(data))
	}
	s.refreshMode("all")
	request(s)
	data, _ = os.ReadFile(calls)
	if string(data) != "xx" {
		t.Fatal("all did not retry preview", string(data))
	}
}

func TestLegacyMetadataCycleMigration(t *testing.T) {
	s := service(t)
	f := add(t, s, "legacy.JPG")
	f.MetadataCycle = 0
	s.state.MetadataCycle = 0
	s.save()
	loaded, err := Open(s.input, s.media, s.data, time.Second, 1)
	if err != nil {
		t.Fatal(err)
	}
	p := loaded.snapshotProgress()
	if !p.Metadata.Active || p.Metadata.Total != 1 || loaded.state.Files[f.ID].MetadataCycle == 0 {
		t.Fatal(p.Metadata)
	}
}
