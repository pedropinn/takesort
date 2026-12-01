//go:build !linux

package web

import "syscall"

func renameNoReplace(_, _ string) error { return syscall.ENOSYS }
