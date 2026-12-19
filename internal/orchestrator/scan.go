package orchestrator

import (
	"github.com/pinn/takesort/internal/appdata"
	"github.com/pinn/takesort/internal/fsutil"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinn/takesort/internal/logmsg"
)

// ScanExisting recursively walks dir, returning all regular files found at any
// depth. Hidden directories (name starts with '.') are deleted with os.RemoveAll
// and skipped. Directories matching or inside ignoreDirs are skipped. Symlinks
// are excluded.
func ScanExisting(dir string, ignoreDirs []string, logger *slog.Logger) ([]string, error) {
	ignoreDirs = append(append([]string{}, ignoreDirs...), appdata.Root(dir))
	var files []string

	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if d.IsDir() {
			// Never process the root directory itself
			if path == dir {
				return nil
			}

			// Hidden directories: delete entirely and skip
			if strings.HasPrefix(d.Name(), ".") {
				logger.Info(logmsg.DirHiddenDeleting, "path", path)
				if removeErr := os.RemoveAll(path); removeErr != nil {
					logger.Error(logmsg.DirHiddenDeleteFailed, "path", path, "error", removeErr)
				}
				return filepath.SkipDir
			}

			// Ignored directories: skip without deleting
			if fsutil.WithinAny(path, ignoreDirs) {
				return filepath.SkipDir
			}

			return nil
		}

		// Skip symlinks
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}

		// Skip files inside ignored directories
		if fsutil.WithinAny(path, ignoreDirs) {
			return nil
		}

		files = append(files, path)
		return nil
	})

	return files, err
}
