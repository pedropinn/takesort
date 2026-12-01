//go:build !linux

package layout

import (
	"errors"
	"fmt"
	"os"
)

func identity(info os.FileInfo) string {
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}

func renameExclusive(src, dst string) error {
	return errors.New("exclusive rename unavailable; original preserved")
}
