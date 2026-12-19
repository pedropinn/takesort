package layout

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pinn/takesort/internal/classifier"
)

func TestCatalogCacheIsolatesCallers(t *testing.T) {
	s := store(t)
	put(t, s, "day/a.wav")
	check(t, s.Register(Entry{ID: "a", Group: "day", Path: "day/a.wav", Kind: classifier.Audio}))

	s.mu.Lock()
	st, err := s.load()
	s.mu.Unlock()
	check(t, err)
	delete(st.Entries, "a")
	st.Pending = append(st.Pending, Move{ID: "x"})

	entries, err := s.Entries()
	check(t, err)
	if len(entries) != 1 || entries[0].ID != "a" {
		t.Fatal("cached catalog changed by a caller", entries)
	}
}

func TestCatalogCacheSeesExternalRewrite(t *testing.T) {
	s := store(t)
	put(t, s, "day/a.wav")
	check(t, s.Register(Entry{ID: "a", Group: "day", Path: "day/a.wav", Kind: classifier.Audio}))
	if _, err := s.Entries(); err != nil {
		t.Fatal(err)
	}

	// Another Store on the same files, like a restarted process, replaces the catalog.
	other := New(s.root, s.inbox, filepath.Dir(s.file))
	put(t, other, "day/b.wav")
	check(t, other.Register(Entry{ID: "b", Group: "day", Path: "day/b.wav", Kind: classifier.Audio}))

	entries, err := s.Entries()
	check(t, err)
	if len(entries) != 2 {
		t.Fatal("stale cached catalog", entries)
	}

	check(t, os.Remove(s.file))
	entries, err = s.Entries()
	check(t, err)
	if len(entries) != 0 {
		t.Fatal("deleted catalog still served from cache", entries)
	}
}
