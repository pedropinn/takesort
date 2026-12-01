//go:build !linux

package web

import "os"

// Without a persistent filesystem identity, rollback must preserve the file.
func fileIdentity(info os.FileInfo) string { return "" }
