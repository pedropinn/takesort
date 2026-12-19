package appdata

import (
	"fmt"
	"github.com/pinn/takesort/internal/fsutil"
	"io"
	"os"
	"path/filepath"
)

// LegacyStateDir is where state lived before it moved into the inbox.
const LegacyStateDir = "/state"

// Prepare creates the inbox and media roots and, when state uses the default
// location inside the inbox, migrates state from LegacyStateDir.
func Prepare(inbox, media, state string) error {
	for _, dir := range []string{media, inbox} {
		if err := os.MkdirAll(dir, 0750); err != nil {
			return fmt.Errorf("create directory %s: %w", dir, err)
		}
	}
	if state == State(inbox) {
		if err := MigrateLegacy(inbox, LegacyStateDir); err != nil {
			return fmt.Errorf("state migration: %w", err)
		}
	}
	return nil
}

// MigrateLegacy copies recognized state from the old mount on first startup.
// The old mount is kept intact; a populated new state is never overwritten.
func MigrateLegacy(inbox, legacy string) error {
	if err := Check(inbox); err != nil {
		return err
	}
	target := State(inbox)
	if entries, err := os.ReadDir(target); err == nil && len(entries) > 0 {
		return nil
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	files := []string{}
	for _, name := range []string{"state.json", "layout.json"} {
		info, err := os.Lstat(filepath.Join(legacy, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("legacy state is not a regular file: %s", name)
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		return nil
	}
	if err := os.MkdirAll(inbox, 0750); err != nil {
		return err
	}
	if err := os.MkdirAll(Root(inbox), 0750); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(Root(inbox), ".state-migration-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	for _, name := range files {
		if err = copyState(filepath.Join(legacy, name), filepath.Join(temp, name)); err != nil {
			return err
		}
	}
	if err = fsutil.SyncDir(temp); err != nil {
		return err
	}
	// Rename can replace only a still-empty directory, preserving concurrent state.
	if err = os.Rename(temp, target); err != nil {
		return err
	}
	return fsutil.SyncDir(Root(inbox))
}
func copyState(src, dst string) (result error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	before, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
	if err != nil {
		return err
	}
	defer func() {
		if err := out.Close(); result == nil {
			result = err
		}
	}()
	if _, err = io.Copy(out, in); err != nil {
		return err
	}
	after, err := in.Stat()
	if err != nil {
		return err
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("legacy state changed during migration")
	}
	return out.Sync()
}
