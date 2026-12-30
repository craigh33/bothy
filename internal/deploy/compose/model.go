package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

type model struct {
	Name     string                                `json:"name"`
	Services map[string]map[string]json.RawMessage `json:"services"`
	Volumes  map[string]map[string]json.RawMessage `json:"volumes,omitempty"`
	Networks map[string]map[string]json.RawMessage `json:"networks,omitempty"`
}

const ownerLabel = "dev.bothy.instance"

// Resolve lets the installed Compose CLI evaluate a trusted project. Keep its output in memory.
func (e Engine) Resolve(ctx context.Context, dir string, s Spec, p Plan, owner string) ([]byte, error) {
	if len(p.Findings) != 0 {
		return nil, errors.New("review the Compose findings with bothy plan before starting")
	}
	args := []string{"compose", "--project-name", p.Project}
	for _, file := range s.Files {
		args = append(args, "--file", filepath.Join(dir, file))
	}
	for _, key := range p.Profiles {
		args = append(args, "--profile", key)
	}
	out, err := e.output(ctx, nil, append(args, "config", "--format", "json")...)
	if err != nil {
		return nil, err
	}
	// Compose config escapes literal dollars. Decode those before adding raw links and emulator settings.
	out = strings.ReplaceAll(out, "$$", "$")
	var resolved model
	decoder := json.NewDecoder(strings.NewReader(out))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&resolved) != nil || resolved.Name != p.Project || len(resolved.Services) == 0 {
		return nil, errors.New("unsupported resolved Compose configuration")
	}
	if err = resolved.validate(p, owner); err != nil {
		return nil, err
	}
	if err = resolved.addEmulators(p, owner, s.AzureKey); err != nil {
		return nil, err
	}
	if err = resolved.applyLinks(s.Links); err != nil {
		return nil, err
	}
	data, err := json.Marshal(resolved)
	if err != nil {
		return nil, err
	}
	// Compose interpolates its input again when reading the reviewed model from stdin.
	return bytes.ReplaceAll(data, []byte("$"), []byte("$$")), nil
}

func (m model) validate(p Plan, owner string) error {
	labels, err := json.Marshal(map[string]string{ownerLabel: owner})
	if err != nil {
		return err
	}
	if err = m.scopeResources(p.Project, labels); err != nil {
		return err
	}
	selected := []string{}
	for _, svc := range p.Services {
		if svc.Enabled && svc.Emulator == "" {
			selected = append(selected, svc.Name)
		}
	}
	if !slices.Equal(selected, slices.Sorted(maps.Keys(m.Services))) {
		return errors.New("resolved Compose services differ from the plan")
	}
	for _, svc := range p.Services {
		if !svc.Enabled || svc.Emulator != "" {
			continue
		}
		fields := m.Services[svc.Name]
		required := 0
		if svc.Function != nil {
			required = svc.Function.Port
		}
		if !validPorts(fields["ports"], required) {
			return errors.New("publish function ports and use only dynamic loopback TCP bindings")
		}
		if !m.allowedService(fields) {
			return errors.New(
				"use published images, private named volumes, default networking and dynamic loopback TCP ports",
			)
		}
		fields["labels"] = labels
	}
	return nil
}

func (m model) allowedService(fields map[string]json.RawMessage) bool {
	allowed := []string{
		"image",
		"command",
		"entrypoint",
		"environment",
		"depends_on",
		"healthcheck",
		"networks",
		"volumes",
		"ports",
		"profiles",
		"working_dir",
		"user",
		"read_only",
		"init",
		"restart",
		"stop_grace_period",
		"expose",
		"platform",
	}
	for field := range fields {
		if !slices.Contains(allowed, field) {
			return false
		}
	}
	var image string
	if json.Unmarshal(fields["image"], &image) != nil || image == "" {
		return false
	}
	if data, ok := fields["networks"]; ok {
		var networks map[string]json.RawMessage
		if json.Unmarshal(data, &networks) != nil || len(networks) != 1 || string(networks["default"]) != "null" {
			return false
		}
	}
	return m.validMounts(fields["volumes"])
}

func (m model) validMounts(data json.RawMessage) bool {
	if data != nil {
		var volumes []struct {
			Type   string `json:"type"`
			Source string `json:"source"`
		}
		if json.Unmarshal(data, &volumes) != nil {
			return false
		}
		for _, v := range volumes {
			if v.Type != "volume" || m.Volumes[v.Source] == nil {
				return false
			}
		}
	}
	return true
}

func validPorts(data json.RawMessage, required int) bool {
	found := required == 0
	if data != nil {
		var ports []struct {
			Target    int    `json:"target"`
			Protocol  string `json:"protocol"`
			Published string `json:"published"`
			Host      string `json:"host_ip"`
		}
		if json.Unmarshal(data, &ports) != nil {
			return false
		}
		for _, port := range ports {
			found = found || port.Target == required
			if port.Host != loopback || port.Published != "" && port.Published != "0" || port.Protocol != "tcp" {
				return false
			}
		}
	}
	return found
}

func (m model) scopeResources(project string, labels json.RawMessage) error {
	for _, group := range []map[string]map[string]json.RawMessage{m.Volumes, m.Networks} {
		for key, fields := range group {
			var name string
			if !label.MatchString(key) || json.Unmarshal(fields["name"], &name) != nil || name != project+"_"+key {
				return errors.New("expected project-scoped Compose names")
			}
			for field, value := range fields {
				if field != "name" && (field != "ipam" || string(value) != "{}") {
					return errors.New("use local Compose volumes and default networks without overrides")
				}
			}
			fields["labels"] = labels
		}
	}
	return nil
}

func (m model) applyLinks(links map[string][]Link) error {
	for name, items := range links {
		fields := m.Services[name]
		if fields == nil {
			continue
		}
		env := map[string]json.RawMessage{}
		if raw, ok := fields["environment"]; ok {
			if json.Unmarshal(raw, &env) != nil || env == nil {
				return errors.New("invalid Compose environment")
			}
		}
		for _, link := range items {
			if _, exists := env[link.Variable]; exists {
				return errors.New("linked variable already defined in Compose")
			}
			env[link.Variable], _ = json.Marshal(link.URL)
		}
		data, err := json.Marshal(env)
		if err != nil {
			return err
		}
		fields["environment"] = data
	}
	return nil
}
