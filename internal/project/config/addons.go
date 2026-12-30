package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"go.yaml.in/yaml/v3"
)

type addonResolver struct {
	cfg       *Config
	checkout  bool
	services  map[string]Service
	connected map[string]bool
}

// Connect only enabled services, but validate disabled projects as well.
func (r *addonResolver) connect(n string, p *Project) error {
	if len(p.Connect) == 0 {
		return nil
	}
	if p.Overlay != "" && p.DevPatch == nil {
		return fmt.Errorf("%s: configure connections in the custom overlay", n)
	}
	existing, taken, err := p.connectionVariables()
	if err != nil {
		return fmt.Errorf("%s: %w", n, err)
	}
	var env []any
	for _, name := range p.Connect {
		service, ok := r.services[name]
		if !ok || (r.checkout && service.Image != "") {
			return fmt.Errorf("%s: unknown service connection %q", n, name)
		}

		values, err := service.connectionEnv(n, name, taken)
		if err != nil {
			return err
		}
		env = append(env, values...)
		if _, existing := r.cfg.Connections[name]; existing {
			continue
		}
		a := r.cfg.Addons[name]
		if !a.builtIn() {
			return fmt.Errorf("%s: connect requires the built-in %s service", n, name)
		}
		if !*p.Deploy {
			continue
		}
		if r.cfg.Addons == nil {
			r.cfg.Addons = map[string]Addon{}
		}
		r.cfg.Addons[name] = a
		r.connected[name] = true
	}
	if p.Container == nil {
		p.Container = object{}
	}
	p.Container["env"] = append(env, existing...)
	return nil
}

func (p *Project) connectionVariables() ([]any, map[string]bool, error) {
	existing, ok := p.Container["env"].([]any)
	if !ok && p.Container["env"] != nil {
		return nil, nil, errors.New("container.env must be a list")
	}
	taken := map[string]bool{}
	for name := range p.Env {
		taken[name] = true
	}
	for _, entry := range existing {
		item, _ := entry.(object)
		key, _ := item[nameField].(string)
		if taken[key] {
			return nil, nil, fmt.Errorf("duplicate environment variable %s", key)
		}
		taken[key] = true
	}
	return existing, taken, nil
}

func (service Service) connectionEnv(n, name string, taken map[string]bool) ([]any, error) {
	var env []any
	if name == LGTM && !taken["OTEL_SERVICE_NAME"] {
		env = append(env, object{nameField: "OTEL_SERVICE_NAME", "value": n})
		taken["OTEL_SERVICE_NAME"] = true
	}
	for _, key := range append(slices.Sorted(maps.Keys(service.Env)), slices.Sorted(maps.Keys(service.SecretKeys))...) {
		if taken[key] {
			return nil, fmt.Errorf("%s: connecting to %s would overwrite %s", n, name, key)
		}
		taken[key] = true
		item := object{nameField: key}
		if secretKey, ok := service.SecretKeys[key]; ok {
			item["valueFrom"] = object{"secretKeyRef": object{nameField: service.Secret, keyField: secretKey}}
		} else {
			item["value"] = service.Env[key]
		}
		env = append(env, item)
	}

	return env, nil
}

func (r *addonResolver) resolve(base string) error {
	c := r.cfg
	builtins := Builtins()
	for name, addon := range c.Addons {
		if !Name.MatchString(name) {
			return fmt.Errorf("invalid add-on %q", name)
		}
		builtin := slices.Contains(builtins, name)
		if err := addon.readFile(name, base, builtin); err != nil {
			return err
		}
		if err := r.applyPreset(name, &addon); err != nil {
			return err
		}
		if !builtin && (r.checkout || c.Projects[name] != nil || c.Jobs[name] != nil || !addon.customWorkload()) {
			return fmt.Errorf("invalid or conflicting add-on %s", name)
		}
		if name == Postgres && addon.Databases != nil {
			if c.Databases != nil {
				return errors.New("define databases only once")
			}
			c.Databases = addon.Databases
		}
		addon.Overlay = ResolvePath(base, addon.Overlay)
		c.Addons[name] = addon
	}
	return nil
}

func (a *Addon) builtIn() bool {
	return a.File == "" && a.Overlay == "" && (a.Image == "" || a.Preset)
}

func (a *Addon) customWorkload() bool {
	return a.Image != "" && a.File == "" && a.Overlay == "" && a.Patches == nil && a.Images == nil && a.Databases == nil
}

func (a *Addon) readFile(name, base string, builtin bool) error {
	if a.File == "" {
		return nil
	}
	if builtin || a.Resources != nil || a.Image != "" || a.Overlay != "" || a.Databases != nil || a.Images != nil ||
		a.Patches != nil ||
		a.Env != nil ||
		a.Pod != nil ||
		a.Container != nil ||
		a.Ports != nil {
		return fmt.Errorf("%s: file must be the only custom add-on field", name)
	}
	data, err := os.ReadFile(ResolvePath(base, a.File))
	if err != nil {
		return err
	}
	*a = Addon{}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	return decoder.Decode(a)
}

func (r *addonResolver) applyPreset(name string, a *Addon) error {
	defaults := r.services[name]
	if r.checkout || defaults.Image == "" || a.Image != "" {
		if a.Resources != nil {
			return fmt.Errorf("%s: resources require a built-in cloud emulator", name)
		}
		return nil
	}
	if a.Resources != nil {
		if err := a.Resources.Validate(name); err != nil {
			return fmt.Errorf("%s resources: %w", name, err)
		}
	}
	a.Preset = true
	a.Image = defaults.Image
	if a.Ports == nil {
		a.Ports = slices.Clone(defaults.Ports)
	}
	managed := defaults.managed(name)
	if managed {
		if err := a.validateManaged(name, defaults); err != nil {
			return err
		}
	}
	// Keep the internal ports needed by apps even if host forwarding is disabled.
	if managed || r.connected[name] {
		for _, d := range defaults.Ports {
			if !slices.ContainsFunc(
				a.Ports,
				func(p Port) bool { return p.Port == d.Port && (p.Protocol == "" || p.Protocol == TCP) },
			) {
				a.Ports = append(a.Ports, Port{Port: d.Port})
			}
		}
	}
	return nil
}

func (a *Addon) validateManaged(name string, defaults Service) error {
	if a.Container != nil || a.Pod != nil || a.Env != nil {
		return fmt.Errorf("%s: set an explicit custom image to override the managed container", name)
	}
	for i, port := range a.Ports {
		if slices.ContainsFunc(a.Ports[:i], func(other Port) bool { return other.Port == port.Port }) {
			return fmt.Errorf("%s: duplicate preset port %d", name, port.Port)
		}
		if !slices.ContainsFunc(defaults.Ports, func(d Port) bool { return d.Port == port.Port }) ||
			port.Protocol != "" && port.Protocol != TCP ||
			(name == kafka && port.Port == kafkaPort && port.Local != 0) {
			return fmt.Errorf("%s: invalid preset port %d, see bothy addons", name, port.Port)
		}
	}
	return nil
}
