package web

import (
	"github.com/pinn/takesort/internal/classifier"
	"github.com/pinn/takesort/internal/importerr"
	"github.com/pinn/takesort/internal/layout"
	"os"
	"path/filepath"
)

func (s *Service) layoutSeeds() []layout.Entry {
	entries := []layout.Entry{}
	for _, f := range s.state.Files {
		if f.Status == "done" && f.Destination != "DELETE" && f.resultDigest() != "" {
			group := f.LayoutGroup
			if group == "" {
				group = layout.LegacyGroup(f.Destination, classifier.Classify(f.Path))
			}
			if group == "" {
				continue
			}
			entries = append(entries, layout.Entry{ID: "web:" + f.ID, Group: group, Path: f.Destination, Kind: classifier.Classify(f.Path), Digest: f.resultDigest()})
		}
	}
	return entries
}
func (s *Service) adaptivePlan(items []PlanItem) ([]PlanItem, error) {
	profiles := map[string]layout.Profile{}
	selected := map[string]bool{}
	for _, item := range items {
		selected[item.ID] = true
		if item.Action == "move" {
			p := profiles[item.Group]
			p.Include(classifier.Classify(item.Source))
			profiles[item.Group] = p
		}
	}
	moves := map[string][]layout.Move{}
	warnings := map[string][]importerr.Detail{}
	seeds := s.layoutSeeds()
	for group, p := range profiles {
		for _, f := range s.state.Files {
			if !selected[f.ID] && f.LayoutGroup == group && (f.Status == "queued" || f.Status == "moving") {
				return nil, importerr.New(importerr.LayoutBusy, "grupo em importação; revise ao terminar")
			}
		}
		resolved, m, err := s.layout.Preview(group, p, seeds)
		if err != nil {
			return nil, err
		}
		warnings[group], err = s.layout.Warnings(group, seeds)
		if err != nil {
			return nil, err
		}
		profiles[group] = resolved
		moves[group] = m
	}
	targets := map[string]bool{}
	for _, m := range moves {
		for _, v := range m {
			targets[v.Destination] = true
		}
	}
	for i := range items {
		item := &items[i]
		if item.Action != "move" {
			continue
		}
		item.Profile = profiles[item.Group]
		item.Warnings = warnings[item.Group]
		delete(warnings, item.Group)
		item.Moves = moves[item.Group]
		item.LayoutRevision = layout.Revision(item.Moves)
		item.Destination = filepath.Join(item.Group, item.Profile.Folder(classifier.Classify(item.Source)), filepath.Base(item.Destination))
		full, err := s.destinationPath(item.Destination)
		if err == nil {
			if _, e := os.Lstat(full); e == nil {
				err = importerr.New(importerr.DestinationExists, "destino já existe")
			} else if !os.IsNotExist(e) {
				err = e
			}
		}
		if targets[item.Destination] {
			err = importerr.New(importerr.DestinationCollision, "dois arquivos possuem o mesmo destino")
		}
		targets[item.Destination] = true
		if err != nil {
			item.Error = err.Error()
			item.ErrorDetails = importerr.Details(err)
		}
	}
	return items, nil
}
