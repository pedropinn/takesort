package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pinn/takesort/internal/classifier"
	"github.com/pinn/takesort/internal/mover"
)

type PlanItem struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Action      string `json:"action"`
	Error       string `json:"error"`
}

func (s *Service) plan(o Options) ([]PlanItem, error) {
	if filepath.IsAbs(o.Subfolder) {
		return nil, errors.New("subpasta precisa ser relativa")
	}
	if _, e := safePath(s.media, o.Subfolder); e != nil {
		return nil, e
	}
	switch o.Layout {
	case "", "default", "none", "type", "camera", "type/camera", "camera/type":
	default:
		return nil, errors.New("organização inválida")
	}
	for _, v := range o.Descriptions {
		if e := component(strings.TrimSpace(v)); e != nil {
			return nil, e
		}
	}
	result := []PlanItem{}
	seen := map[string]bool{}
	destinations := map[string]bool{}
	for _, id := range o.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		f := s.state.Files[id]
		if f == nil {
			return nil, errors.New("arquivo não encontrado")
		}
		p := PlanItem{ID: id, Source: f.Path, Action: "move"}
		if f.Status != "pending" && f.Status != "error" {
			p.Error = "arquivo indisponível ou em processamento"
		}
		if f.Conflict {
			p.Error = "câmeras divergentes na associação"
		}
		if f.Kind == "unknown" {
			p.Action = "keep"
			p.Error = "formato desconhecido: preservado para revisão"
		}
		date := f.Date
		if v := o.Dates[id]; v != "" {
			date = v
		}
		t, e := time.Parse("2006-01-02", date)
		if e != nil {
			return nil, errors.New("data inválida")
		}
		if f.Kind == "trash" {
			p.Action = "delete"
		} else if f.Kind != "unknown" {
			dir := ""
			if o.Layout == "default" || o.Layout == "" {
				dir = mover.BuildDestPath(s.media, t, classifier.Classify(f.Path))
				r, _ := filepath.Rel(s.media, dir)
				dir = filepath.Join(o.Subfolder, r)
			} else {
				day := date
				if suffix := strings.TrimSpace(o.Descriptions[date]); suffix != "" {
					day += " " + suffix
				}
				dir = filepath.Join(o.Subfolder, t.Format("2006"), day)
				camera := f.Camera
				if camera == "" {
					camera = "não identificada"
				}
				if e := component(camera); e != nil {
					return nil, e
				}
				switch o.Layout {
				case "type":
					dir = filepath.Join(dir, f.Kind)
				case "camera":
					dir = filepath.Join(dir, camera)
				case "type/camera":
					dir = filepath.Join(dir, f.Kind, camera)
				case "camera/type":
					dir = filepath.Join(dir, camera, f.Kind)
				}
			}
			name := filepath.Base(f.Path)
			if f.Kind == "proxy" {
				name = strings.TrimSuffix(name, filepath.Ext(name)) + ".mp4"
			}
			p.Destination = filepath.Join(dir, name)
			full, e := safePath(s.media, p.Destination)
			if e != nil {
				p.Error = e.Error()
			} else if _, e = os.Lstat(full); e == nil {
				p.Error = "destino já existe"
			} else if !os.IsNotExist(e) {
				p.Error = e.Error()
			}
			if destinations[p.Destination] {
				p.Error = "dois arquivos possuem o mesmo destino"
			}
			destinations[p.Destination] = true
		}
		result = append(result, p)
	}
	return result, nil
}
func digest(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func syncDir(path string) error {
	d, e := os.Open(path)
	if e != nil {
		return e
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}

// execute persists intent before creating a destination. Recovery only removes a
// source after both source and destination match the journaled content digest.
func (s *Service) execute(f *File) error {
	src, e := safePath(s.input, f.Path)
	if e != nil {
		return e
	}
	st, e := os.Stat(src)
	if os.IsNotExist(e) && f.Status == "moving" {
		if f.Destination == "DELETE" {
			f.Status = "done"
			return s.persist(f)
		}
		dst, de := safePath(s.media, f.Destination)
		if de != nil {
			return de
		}
		d, de := digest(dst)
		if de == nil && d == f.Digest {
			f.Status = "done"
			return s.persist(f)
		}
		return errors.New("origem ausente; recuperação requer revisão")
	}
	if e != nil {
		return e
	}
	if st.Size() != f.Size || !st.ModTime().Equal(f.Modified) {
		return errors.New("arquivo mudou desde a revisão")
	}
	if f.Destination == "DELETE" {
		f.Status = "moving"
		if e = s.persist(f); e != nil {
			return e
		}
		if e = os.Remove(src); e != nil {
			return e
		}
		f.Status = "done"
		return s.persist(f)
	}
	dst, e := safePath(s.media, f.Destination)
	if e != nil {
		return e
	}
	if f.Status != "moving" {
		if _, e = os.Lstat(dst); !os.IsNotExist(e) {
			return errors.New("destino já existe")
		}
		f.Digest, e = digest(src)
		if e != nil {
			return e
		}
		f.Status = "moving"
		if e = s.persist(f); e != nil {
			return e
		}
	}
	if _, e = os.Stat(dst); os.IsNotExist(e) {
		if e = os.MkdirAll(filepath.Dir(dst), 0750); e != nil {
			return e
		}
		if _, e = safePath(s.media, f.Destination); e != nil {
			return e
		}
		// Same-volume publication is a no-overwrite hard link: no media copy.
		linkErr := os.Link(src, dst)
		if linkErr != nil && !errors.Is(linkErr, syscall.EXDEV) {
			return linkErr
		}
		if linkErr != nil {
			temp := filepath.Join(filepath.Dir(dst), ".takesort-"+f.ID)
			out, e := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
			if os.IsExist(e) {
				if e = os.Remove(temp); e != nil {
					return e
				}
				out, e = os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
			}
			if e != nil {
				return e
			}
			in, e := os.Open(src)
			if e != nil {
				_ = out.Close()
				return e
			}
			_, ce := io.Copy(out, in)
			_ = in.Close()
			if ce == nil {
				ce = out.Sync()
			}
			closeErr := out.Close()
			if ce != nil {
				return ce
			}
			if closeErr != nil {
				return closeErr
			}
			d, e := digest(temp)
			if e != nil || d != f.Digest {
				return errors.New("verificação da cópia falhou")
			}
			_ = os.Chtimes(temp, f.Modified, f.Modified)
			if e = os.Link(temp, dst); e != nil {
				return e
			}
			if e = syncDir(filepath.Dir(dst)); e != nil {
				return e
			}
			_ = os.Remove(temp)
		}
		if e = syncDir(filepath.Dir(dst)); e != nil {
			return e
		}

	} else if e != nil {
		return e
	}
	a, e := digest(src)
	if e != nil {
		return e
	}
	b, e := digest(dst)
	if e != nil {
		return e
	}
	if a != f.Digest || b != f.Digest {
		return errors.New("conteúdo mudou; origem preservada")
	}
	if e = os.Remove(src); e != nil {
		return e
	}
	if e = syncDir(filepath.Dir(src)); e != nil {
		return e
	}
	f.Status = "done"
	f.Error = ""
	return s.persist(f)
}
func (s *Service) persist(f *File) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := *f
	s.state.Files[f.ID] = &copy
	return s.save()
}

func (s *Service) work() error {
	// The mutex also serializes manual confirmation against deadline processing.
	for _, f := range s.state.Files {
		if f.Status == "moving" || f.Status == "queued" {
			copy := *f
			s.mu.Unlock()
			err := s.execute(&copy)
			s.mu.Lock()
			if e := err; e != nil {
				f = s.state.Files[copy.ID]
				f.Status = "error"
				f.Error = e.Error()
				if e = s.save(); e != nil {
					return e
				}
			}
			return nil
		}
	}
	ids := []string{}
	for _, f := range s.state.Files {
		if f.Status == "pending" && f.Kind != "unknown" && !f.Conflict && !s.now().Before(f.FirstSeen.Add(30*24*time.Hour)) {
			ids = append(ids, f.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	plan, e := s.plan(Options{IDs: ids, Layout: "default"})
	if e != nil {
		return e
	}
	for _, p := range plan {
		f := s.state.Files[p.ID]
		if p.Error != "" {
			f.Status = "error"
			f.Error = p.Error
			continue
		}
		f.Destination = p.Destination
		if p.Action == "delete" {
			f.Destination = "DELETE"
		}
		f.Status = "queued"
	}
	return s.save()
}
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		s.mu.Lock()
		e := s.scan()
		if e == nil {
			e = s.work()
		}
		s.mu.Unlock()
		if e != nil {
			slog.Error("review queue", "error", fmt.Sprint(e))
		}
		s.metadataOne(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
