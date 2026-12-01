package proxy

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/pinn/takesort/internal/mover"
	"github.com/pinn/takesort/internal/safepath"
)

// ProcessProxy renames a proxy file (.lrf/.lrv) to .mp4 and moves it to destDir.
// Rejects symlinks.
func ProcessProxy(src string, destDir string) error {
	if safepath.IsSymlink(src) {
		return fmt.Errorf("refusing to process symlink: %s", src)
	}

	base := filepath.Base(src)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)

	if err := mover.MoveFileNamed(src, destDir, name+".mp4"); err != nil {
		return fmt.Errorf("move proxy: %w", err)
	}
	return nil
}
