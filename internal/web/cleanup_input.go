package web

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pinn/takesort/internal/appdata"
	"github.com/pinn/takesort/internal/sonymeta"
)

type inputSnapshot map[string]os.FileInfo

// inputInventory never follows links, nor traverses application storage.
func (s *Service) inputInventory() (inputSnapshot, error) {
	result := inputSnapshot{}
	err := filepath.WalkDir(s.input, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == s.input {
			return nil
		}
		if appdata.Contains(path, appdata.Root(s.input)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("entrada contém link ou arquivo especial: %s", path)
		}
		rel, err := filepath.Rel(s.input, path)
		if err != nil {
			return err
		}
		result[rel] = info
		return nil
	})
	return result, err
}
func sameInventory(a, b inputSnapshot) bool {
	if len(a) != len(b) {
		return false
	}
	for path, info := range a {
		other := b[path]
		if other == nil || !os.SameFile(info, other) || info.Size() != other.Size() || !info.ModTime().Equal(other.ModTime()) {
			return false
		}
	}
	return true
}

// finalCleanup is invoked with the queue lock held, after confirmed work drains.
// All metadata checks finish before the first residue is removed.
func (s *Service) finalCleanup() error {
	if !s.state.CleanupArmed {
		return nil
	}
	fail := func(err error) error {
		s.state.CleanupError = err.Error()
		return s.save()
	}
	inventory, err := s.inputInventory()
	if err != nil {
		return fail(err)
	}
	files := map[string]*File{}
	for _, f := range s.state.Files {
		if previous := files[f.Path]; previous == nil || previous.Status == StatusDone || f.Status != StatusDone {
			copy := *f
			files[f.Path] = &copy
		}
		if f.Kind != "unknown" && f.Kind != "trash" && (f.Status != StatusDone || f.Error != "" || f.SonyIssue != "") {
			return fail(fmt.Errorf("Limpeza aguardando importação de %s", f.Path))
		}
	}
	for path, info := range inventory {
		f := files[path]
		obs := s.observations[path]
		if f == nil || obs.Count < max(s.checks, 2) || info.Size() != f.Size || !info.ModTime().Equal(f.Modified) || (f.Kind != "unknown" && f.Kind != "trash") {
			return fail(fmt.Errorf("Limpeza suspensa: arquivo novo, alterado ou pendente: %s", path))
		}
		if f.MetadataEdit != nil && f.MetadataEdit.Status != EditDone {
			return fail(fmt.Errorf("Limpeza aguardando revisão de %s", path))
		}
	}
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	// Verification can stream large originals. Keep HTTP and metadata workers responsive.
	verifyErr := func() error {
		s.mu.Unlock()
		defer s.mu.Lock()
		for path := range inventory {
			if !strings.EqualFold(filepath.Ext(path), ".xml") || sonyRoot(path) == "" || (files[path].SonyOriginal == "" && !strings.EqualFold(filepath.Base(filepath.Dir(path)), "CLIP")) {
				continue
			}
			sidecar := files[path]
			original := files[sidecar.SonyOriginal]
			if original == nil || original.Status != StatusDone || original.resultDigest() == "" {
				return fmt.Errorf("XML sem original importado e verificado: %s", path)
			}
			dst, err := s.destinationPath(original.Destination)
			if err != nil {
				return err
			}
			sum, err := s.fileDigest(ctx, dst)
			if err != nil {
				return err
			}
			if sum != original.resultDigest() {
				return fmt.Errorf("Original importado mudou: %s", original.Path)
			}
			src, err := safePath(s.input, path)
			if err != nil {
				return err
			}
			if err := sonymeta.Verify(ctx, src, dst); err != nil {
				return fmt.Errorf("XML preservado %s: %w", path, err)
			}
		}
		return nil
	}()
	if verifyErr != nil {
		return fail(verifyErr)
	}
	for _, f := range s.state.Files {
		if f.Kind != "unknown" && f.Kind != "trash" && (f.Status != StatusDone || f.Error != "" || f.SonyIssue != "") {
			return fail(fmt.Errorf("Limpeza suspensa: importação pendente de %s", f.Path))
		}
	}
	// Save manifest-derived associations before deleting any supporting files.
	if err := s.save(); err != nil {
		return err
	}
	paths := make([]string, 0, len(inventory))
	for path := range inventory {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		current, err := s.inputInventory()
		if err != nil {
			return fail(err)
		}
		if !sameInventory(inventory, current) {
			return fail(fmt.Errorf("Limpeza suspensa: conteúdo da entrada mudou"))
		}
		full, err := safePath(s.input, path)
		if err != nil {
			return fail(err)
		}
		info, err := os.Lstat(full)
		if err != nil {
			return fail(err)
		}
		previous := inventory[path]
		if !os.SameFile(info, previous) || info.Size() != previous.Size() || !info.ModTime().Equal(previous.ModTime()) {
			return fail(fmt.Errorf("Limpeza suspensa: %s mudou", path))
		}
		if err := os.Remove(full); err != nil {
			return fail(fmt.Errorf("Não foi possível limpar %s: %w", path, err))
		}
		delete(inventory, path)
		f := s.state.Files[files[path].ID]
		f.Status = StatusDone
		f.DoneAt = s.now()
		f.Destination = deleteDestination
		f.Error = ""
		f.ErrorDetails = nil
		s.finishProgress(f)
		if err := s.save(); err != nil {
			return err
		}
	}
	if err := s.removeInputDirs(); err != nil {
		return fail(err)
	}
	final, err := s.inputInventory()
	if err != nil {
		return fail(err)
	}
	if len(final) > 0 {
		return fail(fmt.Errorf("Limpeza suspensa: novos arquivos na entrada"))
	}
	// A crash may occur after unlink but before saving that residue's status.
	for _, f := range s.state.Files {
		if f.Kind == "unknown" || f.Kind == "trash" {
			if f.Status != StatusDone {
				f.DoneAt = s.now()
			}
			f.Status, f.Destination, f.Error = StatusDone, deleteDestination, ""
			f.ErrorDetails = nil
			s.finishProgress(f)
		}
	}
	s.state.CleanupArmed = false
	s.state.CleanupError = ""
	return s.save()
}

// Remove only empty directories, preserving app and surfacing permission errors.
func (s *Service) removeInputDirs() error {
	var dirs []string
	err := filepath.WalkDir(s.input, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == s.input {
			return nil
		}
		if appdata.Contains(path, appdata.Root(s.input)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Remove(dirs[i]); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("Não foi possível remover pasta %s: %w", dirs[i], err)
		}
	}
	return nil
}
