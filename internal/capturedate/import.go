package capturedate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/pinn/takesort/internal/importerr"
	"io"
	"os"
	"path/filepath"
	"time"
)

func hash(path string) ([32]byte, error) {
	b, e := os.Open(path)
	if e != nil {
		return [32]byte{}, importerr.Wrap(importerr.SourceOpen, e)
	}
	defer func() { _ = b.Close() }()
	h := sha256.New()
	_, e = io.Copy(h, b)
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, importerr.Wrap(importerr.HashRead, e)
}
func copyFile(src, dst string) error {
	in, e := os.Open(src)
	if e != nil {
		return importerr.Wrap(importerr.SourceOpen, e)
	}
	defer func() { _ = in.Close() }()
	out, e := os.OpenFile(dst, os.O_WRONLY|os.O_TRUNC, 0640)
	if e != nil {
		return importerr.Wrap(importerr.DestinationOpen, e)
	}
	_, e = io.Copy(out, in)
	if e == nil {
		e = out.Sync()
	}
	ce := out.Close()
	if e != nil {
		return importerr.Wrap(importerr.FileClose, e)
	}
	return importerr.Wrap(importerr.FileClose, ce)
}

// Import stages independently and publishes exclusively. A failed metadata edit
// falls back to a fresh, verified copy of the original. It never renames over dst.
func Import(ctx context.Context, src, dst string, date time.Time) (warning string, err error) {
	return ImportRegistered(ctx, src, dst, date, nil)
}

// ImportRegistered persists a verified publication before removing the source.
func ImportRegistered(ctx context.Context, src, dst string, date time.Time, register func(string) error) (warning string, err error) {
	st, err := os.Lstat(src)
	if err != nil {
		return "", importerr.Wrap(importerr.SourceStat, err)
	}
	if !st.Mode().IsRegular() {
		return "", importerr.New(importerr.InvalidPath, "origem inválida")
	}
	original, err := hash(src)
	if err != nil {
		return "", importerr.Wrap(importerr.SourceStat, err)
	}
	if err = os.MkdirAll(filepath.Dir(dst), 0750); err != nil {
		return "", importerr.Wrap(importerr.DirectoryCreate, err)
	}
	file, err := os.CreateTemp(filepath.Dir(dst), ".takesort-date-*")
	if err != nil {
		return "", importerr.Wrap(importerr.DestinationOpen, err)
	}
	temp := file.Name()
	defer func() { _ = os.Remove(temp) }()
	if err = file.Close(); err != nil {
		return "", importerr.Wrap(importerr.FileClose, err)
	}
	if err = copyFile(src, temp); err != nil {
		return "", importerr.Wrap(importerr.TemporaryRemove, err)
	}
	copied, err := hash(temp)
	if err != nil || copied != original {
		return "", importerr.New(importerr.CopyMismatch, "cópia divergente; origem preservada")
	}
	if err = Write(ctx, temp, date); err != nil {
		warning = string(importerr.Details(err)[0].Code) + ": " + "Importado sem atualizar a data nos metadados: " + err.Error()
		if err = copyFile(src, temp); err != nil {
			return warning, importerr.Wrap(importerr.TemporaryRemove, err)
		}
		sum, e := hash(temp)
		if e != nil || sum != original {
			return warning, importerr.New(importerr.SourceChanged, "origem mudou; importação cancelada")
		}
	}
	if err = os.Chtimes(temp, st.ModTime(), st.ModTime()); err != nil {
		return warning, importerr.Wrap(importerr.TimestampWrite, err)
	}
	result, err := hash(temp)
	if err != nil {
		return warning, importerr.Wrap(importerr.TimestampWrite, err)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
	if err != nil {
		return warning, importerr.Wrap(importerr.DestinationOpen, err)
	}
	identity, e := out.Stat()
	if e != nil {
		_ = out.Close()
		return warning, importerr.Wrap(importerr.FileClose, e)
	}
	cleanup := func() {
		if st, e := os.Lstat(dst); e == nil && os.SameFile(identity, st) {
			_ = os.Remove(dst)
		}
	}
	in, e := os.Open(temp)
	if e != nil {
		_ = out.Close()
		cleanup()
		return warning, importerr.Wrap(importerr.FileClose, e)
	}
	_, err = io.Copy(out, in)
	readClose := in.Close()
	if err == nil {
		err = readClose
	}
	if err == nil {
		err = out.Sync()
	}
	ce := out.Close()
	if err == nil {
		err = ce
	}
	if err != nil {
		cleanup()
		return warning, importerr.Wrap(importerr.FileClose, err)
	}
	sum, e := hash(dst)
	current, se := hash(src)
	if e != nil || se != nil || sum != result || current != original {
		cleanup()
		return warning, importerr.New(importerr.ContentMismatch, "verificação falhou; origem preservada")
	}
	if err = os.Chtimes(dst, st.ModTime(), st.ModTime()); err != nil {
		return warning, importerr.Wrap(importerr.TimestampWrite, err)
	}
	if register != nil {
		if err = register(hex.EncodeToString(result[:])); err != nil {
			return warning, err
		}
	}
	return warning, importerr.Wrap(importerr.SourceRemove, os.Remove(src))
}
