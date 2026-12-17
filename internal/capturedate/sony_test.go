package capturedate

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInspectSonyEmbeddedXMLFields(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	root := t.TempDir()
	script := `#!/bin/sh
printf '%s' '[{"File:FileType":"MP4","XML:DeviceModelName":"ZV-E10","XML:CreationDateValue":"2026-12-16T18:06:35-03:00"}]'
`
	if err := os.WriteFile(filepath.Join(root, "exiftool"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	m, err := Inspect(context.Background(), "C0037.MP4")
	if err != nil || m.Model != "ZV-E10" || m.Date.Format("2006-01-02T15:04:05-07:00") != "2026-12-16T18:06:35-03:00" {
		t.Fatal(m, err)
	}
}
