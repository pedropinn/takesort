package layout

import (
	"github.com/pinn/takesort/internal/classifier"
	"os"
	"path/filepath"
	"testing"
)

func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func store(t *testing.T) *Store {
	t.Helper()
	root := t.TempDir()
	s := New(filepath.Join(root, "media"), filepath.Join(root, "in"), filepath.Join(root, "state"))
	check(t, os.MkdirAll(s.root, 0750))
	return s
}
func put(t *testing.T, s *Store, path string) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(filepath.Join(s.root, path)), 0750))
	check(t, os.WriteFile(filepath.Join(s.root, path), []byte(path), 0640))
}
func TestProfiles(t *testing.T) {
	for _, c := range []struct {
		p    Profile
		dirs []string
	}{
		{Profile{true, true, true}, []string{"videos", "photo", "photo/raw", "audio", "videos/proxy"}},
		{Profile{false, true, true}, []string{"", "photo", "photo/raw", "audio", "proxy"}},
		{Profile{true, false, true}, []string{"videos", "", "raw", "audio", "videos/proxy"}},
		{Profile{false, false, true}, []string{"", "", "raw", "", "proxy"}},
	} {
		for i, k := range []classifier.FileType{classifier.Video, classifier.PhotoJPEG, classifier.PhotoRAW, classifier.Audio, classifier.Proxy} {
			if filepath.ToSlash(c.p.Folder(k)) != c.dirs[i] {
				t.Fatal(c, i, c.p.Folder(k))
			}
		}
	}
}
func TestSuccessiveImportsAndRecovery(t *testing.T) {
	s := store(t)
	group := "2026/day"
	path := group + "/sound.wav"
	put(t, s, path)
	check(t, s.Register(Entry{ID: "audio", Group: group, Path: path, Kind: classifier.Audio}))
	p, m, e := s.Preview(group, Profile{Videos: true}, nil)
	check(t, e)
	if len(m) != 1 || m[0].Destination != group+"/audio/sound.wav" {
		t.Fatal(m)
	}
	// Persist intent and simulate a crash immediately after link publication.
	st, e := s.load()
	check(t, e)
	st.Pending = m
	check(t, s.save(st))
	check(t, os.MkdirAll(filepath.Join(s.root, group, "audio"), 0750))
	check(t, os.Link(filepath.Join(s.root, path), filepath.Join(s.root, m[0].Destination)))
	restarted := New(s.root, s.inbox, filepath.Dir(s.file))
	check(t, restarted.Recover())
	if _, e = os.Stat(filepath.Join(s.root, path)); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	check(t, restarted.Apply(group, p, nil))
	video := group + "/clip.mp4"
	put(t, s, video)
	check(t, s.Register(Entry{ID: "video", Group: group, Path: video, Kind: classifier.Video}))
	_, m, e = s.Preview(group, Profile{Photos: true}, nil)
	check(t, e)
	if len(m) != 1 || m[0].Destination != group+"/videos/clip.mp4" {
		t.Fatal(m)
	}
	check(t, s.Apply(group, Profile{Photos: true}, nil))
	entries, e := s.Entries()
	check(t, e)
	if len(entries) != 2 {
		t.Fatal(entries)
	}
}
func TestReorganizationGuards(t *testing.T) {
	for _, scenario := range []string{"changed", "missing", "collision", "symlink"} {
		t.Run(scenario, func(t *testing.T) {
			s := store(t)
			path := "day/clip.mp4"
			put(t, s, path)
			check(t, s.Register(Entry{ID: "v", Group: "day", Path: path, Kind: classifier.Video}))
			switch scenario {
			case "changed":
				check(t, os.WriteFile(filepath.Join(s.root, path), []byte("modified"), 0640))
			case "missing":
				check(t, os.Remove(filepath.Join(s.root, path)))
			case "collision":
				put(t, s, "day/videos/clip.mp4")
			case "symlink":
				check(t, os.Symlink(t.TempDir(), filepath.Join(s.root, "day/videos")))
			}
			if e := s.Apply("day", Profile{Photos: true}, nil); e == nil {
				t.Fatal("unsafe reorganization accepted")
			}
		})
	}
}
func TestIndependentGroupsAndUnregisteredFiles(t *testing.T) {
	s := store(t)
	put(t, s, "a/foreign.JPG")
	put(t, s, "b/sound.wav")
	check(t, s.Register(Entry{ID: "b", Group: "b", Path: "b/sound.wav", Kind: classifier.Audio}))
	p, m, e := s.Preview("a", Profile{Videos: true}, nil)
	check(t, e)
	if p.Photos || p.Audio || len(m) > 0 {
		t.Fatal(p, m)
	}
	check(t, s.Apply("a", p, nil))
	if _, e = os.Stat(filepath.Join(s.root, "a/foreign.JPG")); e != nil {
		t.Fatal(e)
	}
}

func TestRecoveryBeforePublicationAndAfterSourceRemoval(t *testing.T) {
	for _, phase := range []string{"before-link", "after-unlink", "foreign-identical-target"} {
		t.Run(phase, func(t *testing.T) {
			s := store(t)
			path := "day/clip.mp4"
			put(t, s, path)
			check(t, s.Register(Entry{ID: "v", Group: "day", Path: path, Kind: classifier.Video}))
			_, moves, err := s.Preview("day", Profile{Photos: true}, nil)
			check(t, err)
			st, err := s.load()
			check(t, err)
			st.Pending = moves
			check(t, s.save(st))
			src := filepath.Join(s.root, path)
			dst := filepath.Join(s.root, moves[0].Destination)
			check(t, os.MkdirAll(filepath.Dir(dst), 0750))
			switch phase {
			case "after-unlink":
				check(t, os.Link(src, dst))
				check(t, os.Remove(src))
			case "foreign-identical-target":
				check(t, os.WriteFile(dst, []byte(path), 0640))
			}
			err = New(s.root, s.inbox, filepath.Dir(s.file)).Recover()
			if phase == "foreign-identical-target" {
				if err == nil {
					t.Fatal("unowned identical target accepted")
				}
				if _, e := os.Stat(src); e != nil {
					t.Fatal("source removed", e)
				}
				return
			}
			check(t, err)
			entries, err := s.Entries()
			check(t, err)
			if len(entries) != 1 || entries[0].Path != moves[0].Destination {
				t.Fatal(entries)
			}
		})
	}
}
func TestLegacyGroupsAndUnregisteredWarnings(t *testing.T) {
	for _, c := range []struct {
		path  string
		kind  classifier.FileType
		group string
	}{
		{"2026/2026-01-01/photos/jpeg/p.JPG", classifier.PhotoJPEG, "2026/2026-01-01"},
		{"2026/2026-01-01/videos/proxy/p.mp4", classifier.Proxy, "2026/2026-01-01"},
		{"2026/2026-01-01/photos/Camera/p.JPG", classifier.PhotoJPEG, ""},
		{"2026/2026-01-01/Camera/photos/p.JPG", classifier.PhotoJPEG, ""},
	} {
		if got := LegacyGroup(c.path, c.kind); got != c.group {
			t.Fatalf("%s: %s", c.path, got)
		}
	}
	s := store(t)
	put(t, s, "day/foreign.JPG")
	warnings, err := s.Warnings("day", nil)
	check(t, err)
	if len(warnings) != 1 || warnings[0].Code != "IMPORT_LAYOUT_UNREGISTERED" {
		t.Fatal(warnings)
	}
	p, _, err := s.Preview("day", Profile{Videos: true}, nil)
	check(t, err)
	if p.Photos {
		t.Fatal("unregistered file changed layout")
	}
}
func TestGroupGuardsWithoutMoves(t *testing.T) {
	s := store(t)
	put(t, s, "day/clip.mp4")
	check(t, s.Register(Entry{ID: "v", Group: "day", Path: "day/clip.mp4", Kind: classifier.Video}))
	check(t, os.WriteFile(filepath.Join(s.root, "day/clip.mp4"), []byte("changed"), 0640))
	if _, _, err := s.Preview("day", Profile{Videos: true}, nil); err == nil {
		t.Fatal("changed registered file accepted")
	}
}

func TestAutomaticImportCatalogRecovery(t *testing.T) {
	for _, phase := range []string{"before-publication", "after-rename", "after-link", "ambiguous-target"} {
		t.Run(phase, func(t *testing.T) {
			s := store(t)
			check(t, os.MkdirAll(s.inbox, 0750))
			src := filepath.Join(s.inbox, "a.WAV")
			check(t, os.WriteFile(src, []byte("sound"), 0640))
			entry := Entry{ID: "auto:a", Group: "day", Path: "day/a.WAV", Kind: classifier.Audio}
			check(t, s.BeginImport(src, &entry))
			dst := filepath.Join(s.root, entry.Path)
			check(t, os.MkdirAll(filepath.Dir(dst), 0750))
			if phase == "after-rename" {
				check(t, os.Rename(src, dst))
			}
			if phase == "after-link" {
				check(t, os.Link(src, dst))
			}
			if phase == "ambiguous-target" {
				check(t, os.WriteFile(dst, []byte("foreign"), 0640))
			}
			err := New(s.root, s.inbox, filepath.Dir(s.file)).Recover()
			if phase == "ambiguous-target" {
				if err == nil {
					t.Fatal("ambiguous publication adopted")
				}
				content, e := os.ReadFile(src)
				check(t, e)
				if string(content) != "sound" {
					t.Fatal(string(content))
				}
				return
			}
			check(t, err)
			entries, err := s.Entries()
			check(t, err)
			if (phase == "after-rename" || phase == "after-link") && (len(entries) != 1 || entries[0].Kind != classifier.Audio) {
				t.Fatal(entries)
			}
			if phase == "before-publication" && len(entries) != 0 {
				t.Fatal(entries)
			}
		})
	}
}
