package web

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProxyIsNeverImportedAutomatically(t *testing.T) {
	s := service(t)
	video := add(t, s, "clip.MP4")
	proxy := add(t, s, "clip.LRF")
	mustScan(t, s)
	video.DateRead, video.MetadataRead = true, true
	later := s.now().Add(31 * 24 * time.Hour)
	s.now = func() time.Time { return later }
	for i := 0; i < 3; i++ {
		runWork(t, s)
	}
	if got := s.state.Files[video.ID]; got.Status != StatusDone || got.Destination == deleteDestination {
		t.Fatal(got)
	}
	if got := s.state.Files[proxy.ID]; got.Status != StatusDone || got.Destination != deleteDestination {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(s.input, "clip.LRF")); !os.IsNotExist(err) {
		t.Fatal("proxy left in the inbox", err)
	}
	if s.state.CleanupArmed || s.state.CleanupError != "" {
		t.Fatal(s.state.CleanupError)
	}
}

func TestQueuedProxyFromOlderVersionIsReleased(t *testing.T) {
	s := service(t)
	video := add(t, s, "clip.MP4")
	proxy := add(t, s, "clip.LRF")
	imported := add(t, s, "old.LRF")
	if err := os.Remove(filepath.Join(s.input, imported.Path)); err != nil {
		t.Fatal(err)
	}
	imported.Status, imported.Destination = StatusDone, "2026/2026-01-01/proxy/old.mp4"
	for _, f := range []*File{video, proxy} {
		f.Status, f.Destination = StatusQueued, "2026/"+f.Path+".mp4"
	}
	s.enrollProgress([]string{video.ID, proxy.ID})
	s.state.CleanupArmed = true
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(s.input, s.media, s.data, time.Second, 1, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.state.Files[proxy.ID]; got.Status != StatusPending {
		t.Fatal(got)
	}
	if _, enrolled := s.state.ImportSession.Entries[proxy.ID]; enrolled {
		t.Fatal("proxy still counted in the import")
	}
	runWork(t, s)
	mustScan(t, s)
	mustScan(t, s)
	runWork(t, s)
	if s.state.CleanupArmed || s.state.CleanupError != "" || sessionActive(s.state.ImportSession) {
		t.Fatal(s.state.CleanupError)
	}
	if got := s.state.Files[proxy.ID].Destination; got != deleteDestination {
		t.Fatal(got)
	}
	if got := s.state.Files[imported.ID].Destination; got != "2026/2026-01-01/proxy/old.mp4" {
		t.Fatal("history of an imported proxy lost", got)
	}
}
