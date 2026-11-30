package web

import (
	"errors"
	"github.com/pinn/takesort/internal/importerr"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinn/takesort/internal/classifier"
)

func (s *Service) customFirstDay(o Options) (time.Time, error) {
	var first time.Time
	if o.Custom == nil {
		return first, nil
	}
	c := o.Custom
	if c.ExactDays && !c.MergeDays {
		return first, errors.New("subpastas com dias exatos exigem juntar dias")
	}
	if err := component(strings.TrimSpace(c.Description)); err != nil {
		return first, err
	}
	days := map[string]string{}
	for _, id := range o.IDs {
		f := s.state.Files[id]
		if f == nil {
			return first, importerr.New(importerr.FileUnavailable, "arquivo não encontrado")
		}
		date := f.Date
		if v := o.Dates[id]; v != "" {
			date = v
		}
		day, err := time.Parse("2006-01-02", date)
		if err != nil {
			return first, importerr.New(importerr.InvalidDate, "data inválida")
		}
		if first.IsZero() || day.Before(first) {
			first = day
		}
		if c.MergeDays && c.ExactDays {
			short := day.Format("01-02")
			if old, ok := days[short]; ok && old != date {
				return first, errors.New("dias MM-DD repetidos em anos diferentes: importe os anos separadamente")
			}
			days[short] = date
		}
	}
	return first, nil
}
func customDest(o Options, f *File, date, first time.Time) (string, error) {
	c := o.Custom
	parent := date
	suffix := strings.TrimSpace(o.Descriptions[date.Format("2006-01-02")])
	if c.MergeDays {
		parent = first
		suffix = strings.TrimSpace(c.Description)
	}
	day := parent.Format("2006-01-02")
	if suffix != "" {
		day += " " + suffix
	}
	dir := filepath.Join(o.Subfolder, parent.Format("2006"), day)
	if c.MergeDays && c.ExactDays {
		dir = filepath.Join(dir, date.Format("01-02"))
	}
	if c.SeparateCameras {
		camera := f.Camera
		if camera == "" {
			camera = "não identificada"
		}
		if err := component(camera); err != nil {
			return "", importerr.Wrap(importerr.InvalidOptions, err)
		}
		dir = filepath.Join(dir, camera)
	}
	dir = filepath.Join(dir, mediaTypeFolder(f.Kind))
	if classifier.Classify(f.Path) == classifier.PhotoRAW {
		dir = filepath.Join(dir, "raw")
	}
	return dir, nil
}

func mediaTypeFolder(kind string) string {
	if kind == "proxy" {
		return filepath.Join("videos", "proxy")
	}
	return kind
}
