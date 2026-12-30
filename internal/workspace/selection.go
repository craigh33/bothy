package workspace

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

// ServiceSelection describes one project in a workspace launch preview.
type ServiceSelection struct {
	Preview  config.Preview      `json:"-"`
	Name     string              `json:"name"`
	Owner    config.ServiceOwner `json:"owner"`
	Enabled  bool                `json:"enabled"`
	Override string              `json:"override"`
	Source   string              `json:"source"`
	Image    string              `json:"image,omitempty"`
	Default  bool                `json:"-"`
	Preset   bool                `json:"preset,omitempty"`
	Pinned   bool                `json:"-"`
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
	if err = w.validateOwnership(cfg); err != nil {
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
	return w.resolveServices(&cfg, opt)
}

func (w *Workspace) resolveServices(cfg *config.Config, opt config.Options) ([]ServiceSelection, error) {
	local := opt.Enabled
	if err := w.applyDefaults(&opt); err != nil {
		return nil, err
	}
	viaProfile := opt.Profile != "" && opt.Profile == w.defaults.Current.Profile
	rows := make([]ServiceSelection, 0, len(cfg.Projects))
	for _, name := range slices.Sorted(maps.Keys(cfg.Projects)) {
		row := ServiceSelection{
			Name:    name,
			Owner:   config.OwnerBothy,
			Default: cfg.DefaultDeploy(name, opt),
			Preset:  viaProfile,
			Pinned:  slices.Contains(opt.Services, name),
		}
		if enabled, ok := w.defaults.Current.Services[name]; ok {
			row.Default, row.Preset = enabled, true
		}
		switch enabled, set := local[name]; {
		case !set:
			row.Override = defaultChoice
		case enabled:
			row.Override = "enabled"
		default:
			row.Override = "disabled"
		}
		rows = append(rows, row)
	}
	if err := cfg.Resolve(opt); err != nil {
		return nil, err
	}
	if err := w.validateOwnership(*cfg); err != nil {
		return nil, err
	}
	for i := range rows {
		row := &rows[i]
		p := cfg.Projects[row.Name]
		if p.Preview != nil {
			row.Preview = *p.Preview
		}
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
			if strings.Contains(p.Image, "@") {
				row.Image = p.Image
			}
		}
	}
	return rows, nil
}

// ErrLaunchChanged means the reviewed target or timing no longer matches the launch.
var ErrLaunchChanged = errors.New("launch options changed")

// SaveServiceSelections resolves the saved choices under the service writer lock.
// Returning that snapshot avoids treating a second read failure as a failed write.
func (w *Workspace) SaveServiceSelections(
	opt config.Options,
	before, after []ServiceSelection,
) ([]ServiceSelection, error) {
	var saved []ServiceSelection
	err := w.updateServices(func(next map[string]bool) error {
		state, err := readState(w.StatePath, w.Owner)
		switch {
		case errors.Is(err, os.ErrNotExist) && w.State.Namespace == "":
			state = w.State // Projects can be configured before their first launch.
		case err != nil:
			return err
		case !w.State.sameLaunch(state) || w.State.Phase != state.Phase:
			return ErrLaunchChanged
		}
		latest := *w
		latest.State = state
		latest.defaults, latest.defaultsErr = latest.readDefaults()
		opt.Enabled = next
		current, err := latest.serviceSelections(opt)
		if err != nil {
			return err
		}
		if err = applySelectionChanges(next, current, before, after); err != nil {
			return err
		}
		saved, err = latest.serviceSelections(opt)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(saved, func(row ServiceSelection) bool { return row.Enabled }) {
			return errors.New("keep at least one project enabled")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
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
