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

// Connect only enabled services, but validate disabled projects as well.
func (c *Config) connect(n string, p *Project, checkout bool, connected map[string]bool) error {
	if p.Overlay != "" {
		return fmt.Errorf("%s: configure connections in the custom overlay", n)
	}
	existing, ok := p.Container["env"].([]any)
	if !ok && p.Container["env"] != nil {
		return fmt.Errorf("%s: container.env must be a list", n)
	}
	taken := map[string]bool{}
	for key := range p.Env {
		taken[key] = true
	}
	for _, entry := range existing {
		item, _ := entry.(object)
		key, _ := item["name"].(string)
		taken[key] = true
	}
	var env []any
	for _, name := range p.Connect {
		service, ok := Services[name]
		if !ok || (checkout && service.Image != "") {
			return fmt.Errorf("%s: unknown service connection %q", n, name)
		}
		if name == "lgtm" && !taken["OTEL_SERVICE_NAME"] {
			env = append(env, object{"name": "OTEL_SERVICE_NAME", "value": n})
			taken["OTEL_SERVICE_NAME"] = true
		}
		for _, key := range append(slices.Sorted(maps.Keys(service.Env)), slices.Sorted(maps.Keys(service.SecretKeys))...) {
			if taken[key] {
				return fmt.Errorf("%s: connecting to %s would overwrite %s", n, name, key)
			}
			taken[key] = true
			item := object{"name": key}
			if secretKey, ok := service.SecretKeys[key]; ok {
				item["valueFrom"] = object{"secretKeyRef": object{"name": service.Secret, "key": secretKey}}
			} else {
				item["value"] = service.Env[key]
			}
			env = append(env, item)
		}
		a := c.Addons[name]
		if a.File != "" || a.Overlay != "" || a.Image != "" && !a.Preset {
			return fmt.Errorf("%s: connect requires the built-in %s service", n, name)
		}
		if !*p.Deploy {
			continue
		}
		if c.Addons == nil {
			c.Addons = map[string]Addon{}
		}
		c.Addons[name] = a
		connected[name] = true
	}
	if p.Container == nil {
		p.Container = object{}
	}
	p.Container["env"] = append(env, existing...)
	return nil
}

func (c *Config) resolveAddons(base string, checkout bool, connected map[string]bool) error {
	for name, addon := range c.Addons {
		if !Name.MatchString(name) {
			return fmt.Errorf("invalid add-on %q", name)
		}
		builtin := slices.Contains(Builtins, name)
		if addon.File != "" {
			if builtin || addon.Image != "" || addon.Overlay != "" || addon.Databases != nil || addon.Images != nil ||
				addon.Patches != nil ||
				addon.Env != nil ||
				addon.Pod != nil ||
				addon.Container != nil ||
				addon.Ports != nil {
				return fmt.Errorf("%s: file must be the only custom add-on field", name)
			}
			data, err := os.ReadFile(ResolvePath(base, addon.File))
			if err != nil {
				return err
			}
			addon = Addon{}
			decoder := yaml.NewDecoder(bytes.NewReader(data))
			decoder.KnownFields(true)
			if err = decoder.Decode(&addon); err != nil {
				return err
			}
		}
		if defaults := Services[name]; defaults.Image != "" && addon.Image == "" && !checkout {
			addon.Preset = true
			addon.Image = defaults.Image
			if addon.Ports == nil {
				addon.Ports = slices.Clone(defaults.Ports)
			}
			if defaults.Secret != "" || name == "kafka" {
				if addon.Container != nil || addon.Pod != nil || addon.Env != nil {
					return fmt.Errorf("%s: set an explicit custom image to override the managed container", name)
				}
				for i, port := range addon.Ports {
					if slices.ContainsFunc(addon.Ports[:i], func(other Port) bool { return other.Port == port.Port }) {
						return fmt.Errorf("%s: duplicate preset port %d", name, port.Port)
					}
					if !slices.ContainsFunc(defaults.Ports, func(d Port) bool { return d.Port == port.Port }) ||
						port.Protocol != "" && port.Protocol != "TCP" ||
						(name == "kafka" && port.Port == 9092 && port.Local != 0) {
						return fmt.Errorf("%s: invalid preset port %d, see bothy addons", name, port.Port)
					}
				}
			}
			// Keep the internal ports needed by apps even if host forwarding is disabled.
			if defaults.Secret != "" || name == "kafka" || connected[name] {
				for _, d := range defaults.Ports {
					if !slices.ContainsFunc(
						addon.Ports,
						func(p Port) bool { return p.Port == d.Port && (p.Protocol == "" || p.Protocol == "TCP") },
					) {
						addon.Ports = append(addon.Ports, Port{Port: d.Port})
					}
				}
			}
		}
		if !builtin &&
			(checkout || c.Projects[name] != nil || c.Jobs[name] != nil || addon.Image == "" || addon.File != "" || addon.Overlay != "" || addon.Patches != nil || addon.Images != nil || addon.Databases != nil) {
			return fmt.Errorf("invalid or conflicting add-on %s", name)
		}
		if name == "postgres" && addon.Databases != nil {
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
