package workspace

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/project/config"
)

// validateOwnership runs before both a launch and a proposed watch replacement.
// A namespace can be reached by several context aliases, so keep it exclusive.
func (w *Workspace) validateOwnership(cfg config.Config) error {
	if len(w.State.External) == 0 && len(cfg.External) == 0 {
		return nil
	}
	addons, _ := stack.SelectedAddons(cfg)
	for name, ref := range cfg.External {
		if _, addon := cfg.Addons[name]; addon || addons[name] {
			return fmt.Errorf("%s cannot be both an add-on and external", name)
		}
		if ref.Namespace == w.Namespace {
			return fmt.Errorf("%s: external deployments require a separate namespace from %s", name, w.Namespace)
		}
	}
	if !w.State.needsCleanup() {
		return nil
	}
	for name := range cfg.External {
		if slices.Contains(w.State.Selected, name) || slices.Contains(w.State.Addons, name) {
			return fmt.Errorf("run bothy down before changing the owner of %s", name)
		}
	}
	for name, ref := range w.State.External {
		current, exists := cfg.External[name]
		_, addon := cfg.Addons[name]
		if cfg.Projects[name] != nil || cfg.Jobs[name] != nil || addon || addons[name] || exists && current != ref {
			return fmt.Errorf("run bothy down before changing the owner or target of %s", name)
		}
	}
	return nil
}

// RequireManaged checks both the running session and local declarations before
// preparing a service action. A local edit cannot transfer an active service.
func (w *Workspace) RequireManaged(names ...string) error {
	if len(names) == 0 {
		return nil
	}
	if w.File == "" {
		return w.State.External.RequireManaged(names...)
	}
	cfg, err := config.Read(w.File, false)
	if err != nil {
		// Saved operations like logs still work while the next config is incomplete.
		if w.State.Namespace != "" {
			return w.State.External.RequireManaged(names...)
		}
		return err
	}
	if w.State.needsCleanup() {
		if err := w.State.External.RequireManaged(names...); err != nil {
			return err
		}
	}
	return cfg.External.RequireManaged(names...)
}

// ServiceInventory includes reserved workloads. Switch editors use ServiceSelections
// so they only offer controls for projects managed by Bothy.
func (w *Workspace) ServiceInventory(opt config.Options) ([]ServiceSelection, error) {
	cfg, err := config.Read(w.File, false)
	if err != nil {
		return nil, err
	}
	if cfg.Compose != nil {
		p, err := w.composePlan(cfg, opt, cluster.Options{})
		return p.Services, err
	}
	opt.Enabled, err = w.ServiceOverrides()
	if err != nil {
		return nil, err
	}
	rows, err := w.resolveServices(&cfg, opt)
	if err != nil {
		return nil, err
	}
	return inventory(rows, cfg.External), nil
}

func inventory(rows []ServiceSelection, external config.ExternalWorkloads) []ServiceSelection {
	for name, ref := range external {
		rows = append(rows, ServiceSelection{Name: name, Owner: ref.Owner, Source: "external"})
	}
	slices.SortFunc(rows, func(a, b ServiceSelection) int { return cmp.Compare(a.Name, b.Name) })
	return rows
}

// LinkedService resolves only explicitly linked declarations, independently
// of the workspace's managed cluster, images or project build settings.
func (w *Workspace) LinkedService(name string) (config.ExternalWorkload, error) {
	if err := w.CheckCheckout(); err != nil {
		return config.ExternalWorkload{}, err
	}
	cfg, err := config.Read(w.File, false)
	if err != nil {
		return config.ExternalWorkload{}, err
	}
	if err := w.validateOwnership(cfg); err != nil {
		return config.ExternalWorkload{}, err
	}
	ref, ok := cfg.External[name]
	if !ok || ref.Owner != config.OwnerLinked {
		return config.ExternalWorkload{}, fmt.Errorf("%s requires an external service with owner linked", name)
	}
	return ref, nil
}
