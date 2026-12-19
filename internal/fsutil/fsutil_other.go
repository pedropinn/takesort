//go:build !linux

package fsutil

import (
	"os"
	"syscall"
)

// Identity returns "" where no persistent file identity is available.
func Identity(os.FileInfo) string { return "" }

// RenameNoReplace is unavailable here; callers fall back or preserve originals.
func RenameNoReplace(_, _ string) error { return syscall.ENOSYS }
