package web

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/pinn/takesort/internal/dateextract"
)

const (
	dateFilename = "filename"
	dateModtime  = "modtime"
	dateManual   = "manual"
	dateLegacy   = "legacy"
)

func automaticDate(path string, modified time.Time) (string, string) {
	if day, ok := dateextract.ExtractDate(filepath.Base(path)); ok {
		return day.Format("2006-01-02"), dateFilename
	}
	return modified.Format("2006-01-02"), dateModtime
}

// Old records do not distinguish a manual correction from a cached date.
// Only pending CAM files have an explicitly authorized legacy migration.
func refreshDate(f *File) {
	if f.DateSource == "" {
		f.DateSource = dateLegacy
	}
	switch f.Status {
	case "pending", "error", "unstable":
	default:
		return
	}
	if f.DateSource == dateManual {
		return
	}
	if f.DateSource == dateLegacy {
		if !strings.HasPrefix(strings.ToUpper(filepath.Base(f.Path)), "CAM_") {
			return
		}
		if _, ok := dateextract.ExtractDate(filepath.Base(f.Path)); !ok {
			return
		}
	}
	f.Date, f.DateSource = automaticDate(f.Path, f.Modified)
}
