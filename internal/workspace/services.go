package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

// ServicesFile holds project switches independently of the running launch.
const ServicesFile = "services.json"

// ServiceOverrides reads one complete snapshot of the workspace's project switches.
func (w *Workspace) ServiceOverrides() (map[string]bool, error) {
	path := filepath.Join(w.DataDir, ServicesFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}

	var saved map[string]*bool
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("read service overrides in %s: %w", path, err)
	}
	if saved == nil {
		return nil, fmt.Errorf("expected a map of service overrides in %s", path)
	}
	overrides := make(map[string]bool, len(saved))
	for name, enabled := range saved {
		if !config.Name.MatchString(name) || enabled == nil {
			return nil, fmt.Errorf("invalid service override %q in %s", name, path)
		}
		overrides[name] = *enabled
	}
	return overrides, nil
}

// SetServices atomically updates switches while a running dev session holds the launch lock.
func (w *Workspace) SetServices(names []string, mode string) error {
	const reset = "reset"
	if mode != "enable" && mode != "disable" && mode != reset {
		return fmt.Errorf("invalid service switch %q", mode)
	}
	if mode != reset && len(names) == 0 {
		return errors.New("provide at least one service")
	}
	if mode != reset {
		if err := w.RequireManaged(names...); err != nil {
			return err
		}
	}
	return w.updateServices(func(next map[string]bool) error {
		if len(names) == 0 {
			clear(next)
		}
		for _, name := range names {
			if !config.Name.MatchString(name) {
				return fmt.Errorf("invalid service name %q", name)
			}
			if mode == reset {
				delete(next, name)
			} else {
				next[name] = mode == "enable"
			}
		}
		return nil
	})
}

func (w *Workspace) updateServices(change func(map[string]bool) error) (err error) {
	lock, err := store.Lock(filepath.Join(w.DataDir, "services.lock"), false)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()

	current, err := w.ServiceOverrides()
	if err != nil {
		return err
	}
	next := maps.Clone(current)
	if err := change(next); err != nil {
		return err
	}
	if maps.Equal(current, next) {
		return nil
	}
	return store.Save(filepath.Join(w.DataDir, ServicesFile), next)
}
