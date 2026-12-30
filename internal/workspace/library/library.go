// Package library reads portable workspace presets independently of runtime state.
package library

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

// Choices contains only defaults that can be reproduced on another machine.
type Choices struct {
	Profile  string            `yaml:"profile,omitempty"  json:"profile,omitempty"`
	Services map[string]bool   `yaml:"services,omitempty" json:"services,omitempty"`
	Sources  map[string]string `yaml:"sources,omitempty"  json:"sources,omitempty"`
}

// Project identifies the selected checkout independently of its absolute path.
type Project struct {
	Repository  string `yaml:"repository"  json:"repository"`
	Config      string `yaml:"config"      json:"config"`
	Environment string `yaml:"environment" json:"environment"`
}

// Preset binds defaults to a project and environment.
type Preset struct {
	Project `yaml:",inline"`
	Choices `yaml:",inline"`
}

type collection struct {
	Version    int               `yaml:"version"`
	Workspaces map[string]Preset `yaml:"workspaces"`
}

// File preserves unselected entries and comments during an export.
type File struct {
	doc  store.Document
	root yaml.Node
	data collection
}

const stringTag = "!!str"

var configPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]+(/[a-zA-Z0-9_.-]+)*$`)

var errInvalid = errors.New("invalid workspace library, check the version 1 YAML fields and values")

// Read accepts one strict YAML document. Decoder diagnostics can contain private input.
func Read(path string) (*File, error) {
	var err error
	if path == "" {
		path, err = store.ConfigPath("library.yaml")
	} else {
		path, err = filepath.Abs(path)
	}
	if err != nil {
		return nil, err
	}
	doc, err := store.ReadDocument(path)
	if err != nil {
		return nil, errors.New("cannot read workspace library")
	}
	l := &File{doc: doc}
	data := doc.Bytes()
	if data == nil {
		data = []byte("version: 1\nworkspaces: {}\n")
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err = dec.Decode(&l.data); err != nil || !errors.Is(dec.Decode(new(yaml.Node)), io.EOF) {
		return nil, errInvalid
	}
	if l.data.Version != 1 {
		return nil, errors.New("unsupported workspace library version, expected version 1")
	}
	if l.data.Workspaces == nil || yaml.Unmarshal(data, &l.root) != nil || !validTypes(l.root.Content[0], "", 0) {
		return nil, errInvalid
	}
	for name, p := range l.data.Workspaces {
		if !config.Slug.MatchString(name) || !p.Project.valid() || !p.Choices.Valid() {
			return nil, errInvalid
		}
	}
	return l, nil
}

// YAML otherwise coerces nulls and strings into booleans and truncates numeric versions.
func validTypes(n *yaml.Node, parent string, depth int) bool {
	if n.Kind != yaml.MappingNode || n.Anchor != "" || depth > 3 {
		return false
	}
	for i := 0; i < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.ShortTag() != stringTag || k.Anchor != "" || v.Anchor != "" {
			return false
		}
		if v.Kind == yaml.MappingNode {
			if !validTypes(v, k.Value, depth+1) {
				return false
			}
			continue
		}
		want := stringTag
		switch {
		case depth == 0 && k.Value == "version":
			want = "!!int"
		case depth == 3 && parent == "services":
			want = "!!bool"
		}
		if v.Kind != yaml.ScalarNode || v.ShortTag() != want {
			return false
		}
	}
	return true
}

func (p Project) valid() bool {
	return repositoryPattern.MatchString(p.Repository) && filepath.IsLocal(p.Config) &&
		p.Config == filepath.Clean(p.Config) &&
		configPattern.MatchString(p.Config) &&
		config.Slug.MatchString(p.Environment)
}

// Valid checks the closed set of choices before use or publication.
func (c Choices) Valid() bool {
	if c.Profile != "" && !config.Name.MatchString(c.Profile) {
		return false
	}
	for name := range c.Services {
		if !config.Name.MatchString(name) {
			return false
		}
	}
	for name, source := range c.Sources {
		if !config.Name.MatchString(name) || source != "local" && source != "published" {
			return false
		}
	}
	return true
}

// Revision binds the review to this path, symlink target and all named presets.
func (l *File) Revision() string {
	return fmt.Sprintf("%q %q %x", l.doc.Path(), l.doc.Target(), sha256.Sum256(l.doc.Bytes()))
}

// Lookup returns a named preset without resolving paths from its contents.
func (l *File) Lookup(name string) (Preset, bool) {
	p, ok := l.data.Workspaces[name]
	return p, ok
}

// Save replaces only a reviewed alias, keeping other presets and their comments.
func (l *File) Save(name string, p Preset) error {
	if !config.Slug.MatchString(name) || !p.Project.valid() || !p.Choices.Valid() {
		return errInvalid
	}
	var node yaml.Node
	if err := node.Encode(p); err != nil {
		return err
	}
	root := l.root.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value != "workspaces" {
			continue
		}
		entries := root.Content[i+1]
		entries.Style = 0
		j := 0
		for ; j < len(entries.Content); j += 2 {
			if entries.Content[j].Value == name {
				break
			}
		}
		if j < len(entries.Content) {
			entries.Content[j+1] = &node
		} else {
			entries.Content = append(
				entries.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: stringTag, Value: name},
				&node,
			)
		}
	}
	data, err := yaml.Marshal(&l.root)
	if err != nil {
		return err
	}
	if err = l.doc.Save(data); err != nil {
		return err
	}
	l.data.Workspaces[name] = p
	return nil
}

// CheckSources checks disabled projects too, before Resolve filters them out.
func (c Choices) CheckSources(cfg *config.Config) error {
	for _, name := range slices.Sorted(maps.Keys(c.Sources)) {
		mode := c.Sources[name]
		if cfg.ValidateSource(name, mode) != nil {
			return fmt.Errorf("unavailable source for %s", name)
		}
		p := cfg.Projects[name]
		if mode == "published" && p.Image == "" && p.Artifact == nil && p.Helm == nil {
			return fmt.Errorf("%s needs a published image", name)
		}
	}
	return nil
}
