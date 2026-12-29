package web

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pinn/takesort/internal/appdata"
)

// deleteRequest removes files that are still waiting in the inbox. Without
// Expected it only lists what would be deleted; with it, the deletion runs
// only if that list is still exactly the one the user confirmed.
type deleteRequest struct {
	IDs      []string          `json:"ids"`
	Expected map[string]string `json:"expected"`
}

type deleteItem struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Size      int64  `json:"size"`
	Version   string `json:"version"`
	Auxiliary bool   `json:"auxiliary"`
}

type deleteFailure struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

type deleteReply struct {
	Items   []deleteItem    `json:"items"`
	Deleted []string        `json:"deleted"`
	Failed  []deleteFailure `json:"failed"`
}

// deleteGroup is a selected file and the auxiliary files that only serve it.
type deleteGroup struct {
	main       *File
	companions []*File
}

func deleteVersion(f *File) string {
	return fmt.Sprintf("%d:%d", f.Size, f.Modified.UnixNano())
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	var q deleteRequest
	if err := decode(w, r, &q); err != nil {
		importHTTPError(w, err, http.StatusBadRequest)
		return
	}
	if len(q.IDs) == 0 {
		http.Error(w, "selecione arquivos primeiro", http.StatusBadRequest)
		return
	}
	reply, err := s.deleteFiles(q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if len(reply.Deleted) > 0 {
		if err := s.cleanupPreviews(); err != nil {
			slog.Warn("preview cleanup", "error", err)
		}
	}
	jsonReply(w, reply)
}

// deleteFiles validates the whole selection before removing the first file.
func (s *Service) deleteFiles(q deleteRequest) (deleteReply, error) {
	reply := deleteReply{Items: []deleteItem{}, Deleted: []string{}, Failed: []deleteFailure{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	groups, err := s.deleteGroups(q.IDs)
	if err != nil {
		return reply, err
	}
	for _, g := range groups {
		for _, f := range append([]*File{g.main}, g.companions...) {
			if _, err := s.deletablePath(f); err != nil {
				return reply, fmt.Errorf("%s: %w", f.Path, err)
			}
			reply.Items = append(reply.Items, deleteItem{ID: f.ID, Path: f.Path, Size: f.Size, Version: deleteVersion(f), Auxiliary: f != g.main})
		}
	}
	if q.Expected == nil {
		return reply, nil
	}
	if len(q.Expected) != len(reply.Items) {
		return reply, errors.New("os arquivos mudaram; revise a exclusão novamente")
	}
	for _, item := range reply.Items {
		if q.Expected[item.ID] != item.Version {
			return reply, errors.New("os arquivos mudaram; revise a exclusão novamente")
		}
	}
	for _, g := range groups {
		s.deleteGroup(g, &reply)
	}
	s.identify()
	if err := s.save(); err != nil {
		// The files are gone; the next scan drops their records again.
		slog.Error("save after deletion", "error", err)
	}
	return reply, nil
}

// deleteGroup removes the companions first: if one fails, the original stays
// selectable, so the user can retry without leaving orphans behind.
func (s *Service) deleteGroup(g deleteGroup, reply *deleteReply) {
	for _, f := range append(append([]*File{}, g.companions...), g.main) {
		path, err := s.deletablePath(f)
		if err == nil {
			err = os.Remove(path)
		}
		if err != nil {
			slog.Error("delete inbox file", "file", f.Path, "error", err)
			reply.Failed = append(reply.Failed, deleteFailure{Path: f.Path, Error: err.Error()})
			if f != g.main {
				reply.Failed = append(reply.Failed, deleteFailure{Path: g.main.Path, Error: "mantido porque um arquivo auxiliar não pôde ser apagado"})
			}
			return
		}
		slog.Info("inbox file deleted by user", "file", f.Path)
		delete(s.state.Files, f.ID)
		delete(s.observations, f.Path)
		reply.Deleted = append(reply.Deleted, f.Path)
	}
}

// deleteGroups resolves the selection. Only reviewable media can be selected:
// imported files, and files being imported or edited, are refused.
func (s *Service) deleteGroups(ids []string) ([]deleteGroup, error) {
	selected := map[string]bool{}
	mains := []*File{}
	for _, id := range ids {
		if selected[id] {
			continue
		}
		f := s.state.Files[id]
		if f == nil {
			return nil, errors.New("arquivo não encontrado; atualize a lista")
		}
		if auxiliaryKind(f.Kind) || (f.Status != StatusPending && f.Status != StatusError) || f.Attempt != nil {
			return nil, fmt.Errorf("%s: arquivo importado, em importação ou indisponível", f.Path)
		}
		if f.MetadataEdit != nil && (f.MetadataEdit.Status == EditQueued || f.MetadataEdit.Status == EditWriting) {
			return nil, fmt.Errorf("%s: aguarde a alteração da data terminar", f.Path)
		}
		selected[id] = true
		mains = append(mains, f)
	}
	sort.Slice(mains, func(i, j int) bool { return mains[i].Path < mains[j].Path })
	groups := []deleteGroup{}
	taken := map[string]bool{}
	for _, f := range mains {
		g := deleteGroup{main: f}
		for _, c := range s.companions(f, selected) {
			if taken[c.ID] {
				continue
			}
			taken[c.ID] = true
			if c.Status == StatusUnstable {
				return nil, fmt.Errorf("%s: aguardando cópia", c.Path)
			}
			g.companions = append(g.companions, c)
		}
		groups = append(groups, g)
	}
	return groups, nil
}

var sonySidecar = regexp.MustCompile(`(?i)^M[0-9]{2}\.XML$`)

// companions lists the auxiliary files that only serve the video f: proxy,
// .thm and .srt with the same name, and the Sony proxy and XML sidecar. They
// stay while another video that is not being deleted shares the same name.
func (s *Service) companions(f *File, selected map[string]bool) []*File {
	if f.Kind != "videos" {
		return nil
	}
	stem := strings.TrimSuffix(f.Path, filepath.Ext(f.Path))
	clip := sonyRoot(f.Path) != "" && strings.EqualFold(filepath.Base(filepath.Dir(f.Path)), "CLIP")
	shared := false
	result := []*File{}
	for _, other := range s.state.Files {
		if other == f || other.Status == StatusDone {
			continue
		}
		sameStem := strings.TrimSuffix(other.Path, filepath.Ext(other.Path)) == stem
		if !auxiliaryKind(other.Kind) {
			shared = shared || sameStem && other.Kind == "videos" && !selected[other.ID]
			continue
		}
		if other.Status != StatusPending && other.Status != StatusError && other.Status != StatusUnstable || other.needsRecovery() {
			continue
		}
		sidecar := clip && strings.HasPrefix(other.Path, stem) && sonySidecar.MatchString(other.Path[len(stem):])
		if sameStem && other.Kind != "unknown" || other.SonyOriginal == f.Path || other.Path == f.SonyXML || sidecar {
			result = append(result, other)
		}
	}
	if shared {
		return nil
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result
}

// deletablePath confirms that f still is the reviewed regular file inside the
// inbox, never following links nor reaching application storage.
func (s *Service) deletablePath(f *File) (string, error) {
	path, err := safePath(s.input, f.Path)
	if err != nil {
		return "", err
	}
	if path == s.input || appdata.Contains(path, appdata.Root(s.input)) {
		return "", errors.New("pasta app reservada à aplicação")
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "", errors.New("arquivo não está mais na entrada; atualize a lista")
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("não é um arquivo regular")
	}
	if info.Size() != f.Size || !info.ModTime().Equal(f.Modified) {
		return "", errors.New("arquivo mudou desde a revisão; atualize a lista")
	}
	return path, nil
}
