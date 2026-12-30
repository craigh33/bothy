// Package compose inspects Docker Compose projects without evaluating their inputs.
package compose

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/cloud/function"
)

const Runtime = "compose"

// Spec preserves file order. Paths are relative to the project root.
type Spec struct {
	AzureKey  []byte `yaml:"-" json:"-"`
	Functions map[string]function.Target
	Connect   map[string][]string
	Links     map[string][]Link `yaml:"-" json:"-"`
	Files     []string
	Profiles  []string
}

// Link supplies only explicitly selected, validated endpoints to a Compose service.
type Link struct {
	Alias, Variable string
	URL             string `json:"-" yaml:"-"`
}

// Plan contains only public service names, selected profiles and static findings.
type Plan struct {
	Project   string    `json:"project"`
	FileCount int       `json:"fileCount"`
	Profiles  []string  `json:"profiles"`
	Services  []Service `json:"services"`
	Findings  []Finding `json:"findings"`
}

type Service struct {
	Emulator string           `json:"emulator,omitempty"`
	Function *function.Target `json:"function,omitempty"`
	Name     string           `json:"name"`
	Enabled  bool             `json:"enabled"`
	Build    bool             `json:"build"`
	Profiles []string         `json:"profiles,omitempty"`
}

type Finding struct {
	File    int    `json:"file"`
	Service string `json:"service,omitempty"`
	Reason  string `json:"reason"`
}

var label = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$")

// Preview inspects all layers, including services outside the active profile.
// Only Compose itself can resolve interpolated values and the final merged model.
func (s Spec) Preview(dir, id, profile string) (Plan, error) {
	p := Plan{
		Project:   "bothy-" + id,
		FileCount: len(s.Files),
		Profiles:  append([]string{}, s.Profiles...),
		Findings:  []Finding{},
	}
	if profile != "" {
		p.Profiles = []string{profile}
	}
	if len(s.Files) == 0 {
		return Plan{}, errors.New("specify compose.files in order")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Plan{}, err
	}
	defer root.Close()
	services := map[string]Service{}
	for i, file := range s.Files {
		doc, err := readLayer(root, file)
		if err != nil {
			return Plan{}, fmt.Errorf("compose file %d: %w", i+1, err)
		}
		if err = p.inspect(i+1, doc, services); err != nil {
			return Plan{}, err
		}
	}
	if len(services) == 0 {
		return Plan{}, errors.New("expected at least one Compose service")
	}
	if err := s.bindServices(services); err != nil {
		return Plan{}, err
	}
	available := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(services)) {
		svc := services[name]
		svc.Enabled = len(svc.Profiles) == 0
		for _, key := range svc.Profiles {
			available[key] = true
			svc.Enabled = svc.Enabled || slices.Contains(p.Profiles, key)
		}
		p.Services = append(p.Services, svc)
	}
	for _, key := range p.Profiles {
		if !available[key] {
			return Plan{}, errors.New("unknown Compose profile")
		}
	}
	if err := p.addEmulators(services); err != nil {
		return Plan{}, err
	}
	return p, nil
}

func (s Spec) bindServices(services map[string]Service) error {
	for name := range s.Connect {
		if _, ok := services[name]; !ok {
			return errors.New("compose.connect must name declared services")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.Functions)) {
		svc, ok := services[name]
		if !ok {
			return errors.New("compose.functions must name declared services")
		}
		target := s.Functions[name]
		if err := target.Validate(); err != nil {
			return fmt.Errorf("function %s: %w", name, err)
		}
		svc.Function = &target
		services[name] = svc
	}
	return nil
}

const maxLayer = 1 << 20

func readLayer(root *os.Root, file string) (map[string]yaml.Node, error) {
	if !filepath.IsLocal(file) || strings.Contains(file, "$") {
		return nil, errors.New("use a literal path inside the checkout")
	}
	info, err := root.Stat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxLayer {
		return nil, errors.New("expected a regular file up to 1 MiB")
	}
	f, err := root.Open(file)
	if err != nil {
		return nil, errors.New("cannot open file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLayer+1))
	if err != nil || len(data) > maxLayer {
		return nil, errors.New("cannot read file within size limit")
	}
	var doc map[string]yaml.Node
	d := yaml.NewDecoder(bytes.NewReader(data))
	if d.Decode(&doc) != nil || !errors.Is(d.Decode(new(any)), io.EOF) || doc == nil {
		return nil, errors.New("expected one Compose mapping")
	}
	return doc, nil
}

func (p *Plan) inspect(index int, doc map[string]yaml.Node, services map[string]Service) error {
	p.inspectResources(index, doc)
	block, ok := doc["services"]
	if !ok {
		return nil
	}
	var entries map[string]map[string]yaml.Node
	if block.Decode(&entries) != nil || entries == nil {
		return errors.New("expected a Compose service mapping")
	}
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		values := entries[name]
		if !label.MatchString(name) || values == nil {
			return errors.New("expected literal Compose service names and mappings")
		}
		svc := services[name]
		svc.Name = name
		if _, ok := values["build"]; ok {
			svc.Build = true
		}
		if node, ok := values["profiles"]; ok {
			var profiles []string
			if node.Decode(&profiles) != nil || !slices.Contains([]string{"!!seq", ""}, node.Tag) {
				return errors.New("provide literal Compose profiles")
			}
			svc.Profiles = append(svc.Profiles, profiles...)
		}
		if slices.ContainsFunc(svc.Profiles, func(profile string) bool { return !label.MatchString(profile) }) {
			return errors.New("invalid Compose profile")
		}
		services[name] = svc
		for _, reason := range risks(values) {
			p.Findings = append(p.Findings, Finding{File: index, Service: name, Reason: reason})
		}
	}
	return nil
}

func (p *Plan) inspectResources(index int, doc map[string]yaml.Node) {
	for _, field := range []string{"include", "configs", "secrets", "models"} {
		if _, ok := doc[field]; ok {
			p.Findings = append(p.Findings, Finding{File: index, Reason: "review top-level " + field})
		}
	}
	for _, field := range []string{"volumes", "networks"} {
		if group, ok := doc[field]; ok && shared(group) {
			p.Findings = append(p.Findings, Finding{File: index, Reason: "external or unscoped " + field})
		}
	}
}
