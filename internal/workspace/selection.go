package workspace

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/store"
)

// ServiceSelection describes one project in a workspace launch preview.
type ServiceSelection struct {
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Override string `json:"override"`
	Source   string `json:"source"`
	Default  bool   `json:"-"`
	Pinned   bool   `json:"-"`
}

// SaveSources saves a batch of source preferences while the caller holds the launch lock.
func (w *Workspace) SaveSources(names []string, mode string) error {
	if len(names) == 0 {
		return errors.New("provide at least one service")
	}
	if !slices.Contains([]string{"local", "published", defaultChoice}, mode) {
		return fmt.Errorf("invalid source mode %q", mode)
	}
	cfg, err := config.Read(w.File, false)
	if err != nil {
		return err
	}
	next := w.State
	next.Sources = make(map[string]string, len(w.State.Sources))
	maps.Copy(next.Sources, w.State.Sources)
	for _, name := range names {
		if err := cfg.ValidateSource(name, mode); err != nil {
			return err
		}
		if mode == defaultChoice {
			delete(next.Sources, name)
		} else {
			next.Sources[name] = mode
		}
	}
	if err := store.Save(w.StatePath, next); err != nil {
		return err
	}
	w.State = next
	return nil
}

// ServiceSelections resolves each project's saved switches and source in name order.
func (w *Workspace) ServiceSelections(opt config.Options) ([]ServiceSelection, error) {
	overrides, err := w.ServiceOverrides()
	if err != nil {
		return nil, err
	}
	opt.Enabled = overrides
	return w.serviceSelections(opt)
}

func (w *Workspace) serviceSelections(opt config.Options) ([]ServiceSelection, error) {
	cfg, err := config.Read(w.File, false)
	if err != nil {
		return nil, err
	}
	opt.File, opt.Sources = w.File, w.State.Sources
	rows := make([]ServiceSelection, 0, len(cfg.Projects))
	for _, name := range slices.Sorted(maps.Keys(cfg.Projects)) {
		row := ServiceSelection{
			Name:     name,
			Default:  cfg.DefaultDeploy(name, opt),
			Pinned:   slices.Contains(opt.Services, name),
			Override: defaultChoice,
		}
		if enabled, ok := opt.Enabled[name]; ok {
			row.Override = "disabled"
			if enabled {
				row.Override = "enabled"
			}
		}
		rows = append(rows, row)
	}
	if err = cfg.Resolve(opt); err != nil {
		return nil, err
	}
	for i := range rows {
		row := &rows[i]
		p := cfg.Projects[row.Name]
		row.Enabled = *p.Deploy
		switch {
		case !row.Enabled:
			row.Source = "none"
		case *p.Build:
			row.Source = "local"
		case p.Helm != nil && p.Image == "":
			row.Source = "chart"
		default:
			row.Source = "published"
		}
	}
	return rows, nil
}

// SaveServiceSelections commits only edited overrides. Check the current selection
// under the writer lock so an unrelated CLI switch survives a dashboard save.
func (w *Workspace) SaveServiceSelections(opt config.Options, before, after []ServiceSelection) error {
	return w.updateServices(func(next map[string]bool) error {
		opt.Enabled = next
		current, err := w.serviceSelections(opt)
		if err != nil {
			return err
		}
		if err = applySelectionChanges(next, current, before, after); err != nil {
			return err
		}
		candidate, err := w.serviceSelections(opt)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(candidate, func(row ServiceSelection) bool { return row.Enabled }) {
			return errors.New("keep at least one project enabled")
		}
		return nil
	})
}

func applySelectionChanges(next map[string]bool, current, before, after []ServiceSelection) error {
	if len(current) != len(before) || len(before) != len(after) {
		return errors.New("service list changed, reopen the selection")
	}
	for i, old := range before {
		if old.Name != current[i].Name || old.Name != after[i].Name {
			return errors.New("service names changed, reopen the selection")
		}
		if old.Pinned && old != after[i] {
			return fmt.Errorf("%s is pinned by bothy dev", old.Name)
		}
		if old.Override == after[i].Override {
			continue
		}
		if old != current[i] {
			return fmt.Errorf("%s changed, reopen the selection", old.Name)
		}
		switch after[i].Override {
		case defaultChoice:
			delete(next, old.Name)
		case "enabled":
			next[old.Name] = true
		case "disabled":
			next[old.Name] = false
		default:
			return fmt.Errorf("invalid service override for %s", old.Name)
		}
	}
	return nil
}
