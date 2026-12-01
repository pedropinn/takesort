package appdata

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReservedStateOverlapRules(t *testing.T) {
	for _, c := range []struct {
		media, inbox, state string
		valid               bool
	}{
		{"/media", "/media/temp", "/media/temp/app/state", true},
		{"/media", "/input", "/input/app/state", true},
		{"/media", "/input", "/state", true},
		{"/media", "/media/temp", "/media/temp/state", false},
		{"/media", "/media/temp", "/media/temp/app", false},
		{"/media", "/media/temp", "/media/state", false},
		{"/media", "/media/temp", "/media", false},
		{"/input/media", "/input", "/state", false},
	} {
		if err := Validate(c.media, c.inbox, c.state); (err == nil) != c.valid {
			t.Fatal(c, err)
		}
	}
}
func TestLegacyStateMigrationPreservesOriginalAndExistingState(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy")
	input := filepath.Join(root, "temp")
	if err := os.MkdirAll(legacy, 0750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"state.json", "layout.json"} {
		if err := os.WriteFile(filepath.Join(legacy, name), []byte(name), 0640); err != nil {
			t.Fatal(err)
		}
	}
	if err := MigrateLegacy(input, legacy); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"state.json", "layout.json"} {
		b, err := os.ReadFile(filepath.Join(State(input), name))
		if err != nil || string(b) != name {
			t.Fatal(string(b), err)
		}
		if _, err = os.Stat(filepath.Join(legacy, name)); err != nil {
			t.Fatal("legacy source removed", err)
		}
	}
	current := filepath.Join(State(input), "state.json")
	if err := os.WriteFile(current, []byte("current"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacy(input, legacy); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(current)
	if err != nil || string(b) != "current" {
		t.Fatal(string(b), err)
	}
}
