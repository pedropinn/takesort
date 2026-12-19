package cleanup

import (
	"github.com/pinn/takesort/internal/appdata"
	"os"
	"path/filepath"
	"strings"
)

// CleanEmptyDirs walks rootDir bottom-up and removes any empty subdirectories,
// skipping directories that match or are inside any of the ignoreDirs paths.
// The rootDir itself is never removed. Removal failures are ignored, since new
// files may appear between the walk and the removal.
func CleanEmptyDirs(rootDir string, ignoreDirs []string) error {
	ignoreDirs = append(append([]string{}, ignoreDirs...), appdata.Root(rootDir))
	var dirs []string

	err := filepath.WalkDir(rootDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if path == rootDir {
			return nil
		}
		if isInsideIgnored(path, ignoreDirs) {
			return filepath.SkipDir
		}
		dirs = append(dirs, path)
		return nil
	})
	if err != nil {
		return err
	}

	// Bottom-up (deepest first). Failures such as ENOTEMPTY, or a directory
	// removed concurrently, are expected races and simply leave it in place.
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}

	return nil
}

func isInsideIgnored(path string, ignoreDirs []string) bool {
	for _, dir := range ignoreDirs {
		if strings.HasPrefix(path, dir+string(filepath.Separator)) || path == dir {
			return true
		}
	}
	return false
}
