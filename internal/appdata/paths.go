// Package appdata defines the reserved application area inside the inbox.
package appdata

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func Root(inbox string) string     { return filepath.Join(inbox, "app") }
func State(inbox string) string    { return filepath.Join(Root(inbox), "state") }
func Previews(inbox string) string { return filepath.Join(Root(inbox), "previews") }
func Contains(path, root string) bool {
	absolutePath, pathErr := filepath.Abs(path)
	absoluteRoot, rootErr := filepath.Abs(root)
	if pathErr != nil || rootErr != nil {
		return false
	}
	rel, err := filepath.Rel(absoluteRoot, absolutePath)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Validate permits the reserved nested state directory and legacy external state.
// Other overlaps could allow imports or cleanup to consume application data.
func Validate(media, inbox, state string) error {
	if Contains(media, inbox) || Contains(inbox, state) || Contains(media, state) {
		return fmt.Errorf("destino não pode ficar dentro da entrada; estado não pode conter entrada ou mídia")
	}
	if Contains(state, inbox) {
		if filepath.Clean(state) != State(inbox) {
			return fmt.Errorf("estado dentro da entrada deve usar app/state")
		}
		return nil
	}
	if Contains(state, media) {
		return fmt.Errorf("estado dentro da mídia deve usar temp/app/state")
	}
	return nil
}

// Check rejects links or files where reserved application directories belong.
func Check(inbox string) error {
	for _, path := range []string{Root(inbox), State(inbox), Previews(inbox)} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("invalid application directory: %s", path)
		}
	}
	return nil
}
