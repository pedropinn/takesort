package web

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneHistoryForgetsOldImports(t *testing.T) {
	s := service(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	fresh := &File{ID: "fresh", Path: "a.wav", Status: "done", DoneAt: now.Add(-time.Hour)}
	old := &File{ID: "old", Path: "b.wav", Status: "done", DoneAt: now.Add(-8 * 24 * time.Hour)}
	legacyOld := &File{ID: "legacy-old", Path: "c.wav", Status: "done", FirstSeen: now.Add(-40 * 24 * time.Hour)}
	legacyNew := &File{ID: "legacy-new", Path: "e.wav", Status: "done", FirstSeen: now.Add(-time.Hour)}
	pending := &File{ID: "pending", Path: "d.wav", Status: "pending", FirstSeen: now.Add(-60 * 24 * time.Hour)}
	for _, f := range []*File{fresh, old, legacyOld, legacyNew, pending} {
		s.state.Files[f.ID] = f
	}

	s.pruneHistory()

	for _, id := range []string{"old", "legacy-old"} {
		if s.state.Files[id] != nil {
			t.Fatal("expired import kept:", id)
		}
	}
	for _, id := range []string{"fresh", "legacy-new", "pending"} {
		if s.state.Files[id] == nil {
			t.Fatal("recent or pending file removed:", id)
		}
	}
	if !s.state.Files["legacy-new"].DoneAt.IsZero() {
		t.Fatal("pruning must not rewrite kept records")
	}
}

func TestPruneHistoryWaitsForImportAndCleanup(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name  string
		setup func(*Service)
	}{
		{"running import", func(s *Service) {
			s.state.Files["next"] = &File{ID: "next", Path: "n.wav", Status: "queued"}
			s.state.ImportSession = &ImportSession{ID: "x", Entries: map[string]ImportEntry{"next": {ID: "next", Status: "queued"}}}
		}},
		{"armed cleanup", func(s *Service) { s.state.CleanupArmed = true }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := service(t)
			s.now = func() time.Time { return now }
			s.state.Files["old"] = &File{ID: "old", Path: "b.wav", Status: "done", DoneAt: now.Add(-30 * 24 * time.Hour)}
			c.setup(s)
			s.pruneHistory()
			if s.state.Files["old"] == nil {
				t.Fatal("imported record removed too early")
			}
		})
	}
}

func TestPruneHistoryCapsNotifications(t *testing.T) {
	s := service(t)
	s.state.CleanupArmed = true // notifications are capped even when records are kept
	for i := range maxNotifications + 50 {
		s.state.Notifications = append(s.state.Notifications, Notification{ID: fmt.Sprint(i)})
	}
	s.pruneHistory()
	if n := len(s.state.Notifications); n != maxNotifications || s.state.Notifications[0].ID != "50" {
		t.Fatal("notifications not capped to the most recent", n)
	}
}

func TestPruneHistoryAdoptsLegacyImportsIntoLayout(t *testing.T) {
	s := service(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	dest := "2026/2026-01-02/clip.mp4"
	if err := os.MkdirAll(filepath.Join(s.media, filepath.Dir(dest)), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.media, dest), []byte("video"), 0640); err != nil {
		t.Fatal(err)
	}
	s.state.Files["legacy"] = &File{ID: "legacy", Path: "clip.mp4", Kind: "videos", Status: "done", Destination: dest, Digest: "d", FirstSeen: now.Add(-60 * 24 * time.Hour)}

	s.pruneHistory()

	if s.state.Files["legacy"] != nil {
		t.Fatal("legacy import kept")
	}
	entries, err := s.layout.Entries()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].ID != "web:legacy" || entries[0].Path != dest {
		t.Fatal("legacy import not adopted by the layout catalog", entries)
	}
}

func TestNegativeRetentionKeepsHistory(t *testing.T) {
	s := service(t)
	s.doneRetention = -1
	s.state.Files["old"] = &File{ID: "old", Status: "done", DoneAt: time.Now().Add(-365 * 24 * time.Hour)}
	s.pruneHistory()
	if s.state.Files["old"] == nil {
		t.Fatal("history removed despite negative retention")
	}
}

func TestPersistStampsImportTime(t *testing.T) {
	s := service(t)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	f := &File{ID: "f", Path: "a.wav", Kind: "audio", Status: "done", Destination: "DELETE"}
	if err := s.persist(f); err != nil {
		t.Fatal(err)
	}
	if got := s.state.Files["f"].DoneAt; !got.Equal(now) {
		t.Fatal("import time not recorded", got)
	}
}
