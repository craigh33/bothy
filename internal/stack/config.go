package stack

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

var Name = regexp.MustCompile("^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$")
var Slug = regexp.MustCompile("^[a-z]([-a-z0-9]{0,38}[a-z0-9])?$")
var builtins = []string{"inotify", "sealed-secrets", "secrets", "postgres", "databases", "valkey", "unleash", "ministack", "aws-services", "lgtm"}

type object = map[string]any
type Port struct {
	Port     int    `json:"port"`
	Local    int    `yaml:"localPort,omitempty" json:"localPort,omitempty"`
	Protocol string `yaml:",omitempty" json:"protocol,omitempty"`
}
type Project struct {
	Deploy, Build                                      *bool
	Repo, Ref                                          string
	HTTPPort                                           int `yaml:"httpPort"`
	Image, Tag, Context, Dockerfile, Overlay, Platform string
	CGOMain                                            string              `yaml:"cgoMain"`
	BuildArgs                                          map[string]string   `yaml:"buildArgs"`
	BuildSecrets                                       []map[string]string `yaml:"buildSecrets"`
	Ko, Custom, Container, Pod                         object
	Env                                                map[string]string
	Port                                               *int
	Ports                                              []Port
	Lambda                                             *Function
	When                                               []string
}
type Addon struct {
	preset               bool
	File, Overlay, Image string
	Databases            []string
	Images, Patches      []object
	Container, Pod       object
	Env                  map[string]string
	Ports                []Port
}
type Config struct {
	Name      string
	Projects  map[string]*Project
	Profiles  map[string][]string
	Jobs      map[string]*Project
	JobOrder  []string `yaml:"-"`
	Addons    map[string]Addon
	Flags     map[string]bool
	Secrets   map[string]string
	Databases []string
	AWS       AWSConfig
}
type Options struct {
	File, Profile       string
	Services            []string
	Published, Checkout bool
	Sources             map[string]string
}

// Retain declaration order for prerequisite jobs. Local overrides replace lists
// and scalars, and merge only mappings.
func merge(base, patch *yaml.Node) {
	if base.Kind != yaml.MappingNode || patch.Kind != yaml.MappingNode {
		*base = *patch
		return
	}
	for i := 0; i < len(patch.Content); i += 2 {
		key, val := patch.Content[i], patch.Content[i+1]
		j := 0
		for ; j < len(base.Content); j += 2 {
			if base.Content[j].Value == key.Value {
				merge(base.Content[j+1], val)
				break
			}
		}
		if j == len(base.Content) {
			base.Content = append(base.Content, key, val)
		}
	}
}

func Read(file string, checkout bool) (Config, error) {
	var cfg Config
	var doc yaml.Node
	paths := []string{file}
	if !checkout {
		paths = append(paths, strings.TrimSuffix(file, filepath.Ext(file))+".local.yaml")
	}
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if i > 0 && (errors.Is(err, os.ErrNotExist) || err == nil && len(bytes.TrimSpace(data)) == 0) {
			continue
		}
		if err != nil {
			return cfg, err
		}
		var node yaml.Node
		if err = yaml.Unmarshal(data, &node); err != nil {
			return cfg, err
		}
		if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
			return cfg, fmt.Errorf("expected a mapping in %s", path)
		}
		if i == 0 {
			doc = *node.Content[0]
		} else {
			merge(&doc, node.Content[0])
		}
	}
	for i := 0; i < len(doc.Content); i += 2 {
		key, val := doc.Content[i].Value, doc.Content[i+1]
		if key == "jobs" && val.Kind == yaml.MappingNode {
			for j := 0; j < len(val.Content); j += 2 {
				cfg.JobOrder = append(cfg.JobOrder, val.Content[j].Value)
			}
		}
		if key == "addons" && val.Kind == yaml.SequenceNode {
			empty := map[string]object{}
			for _, n := range val.Content {
				if !slices.Contains(builtins, n.Value) && (Services[n.Value].Image == "" || checkout) {
					return cfg, fmt.Errorf("unknown add-on %q", n.Value)
				}
				empty[n.Value] = object{}
			}
			if err := val.Encode(empty); err != nil {
				return cfg, err
			}
		}
	}
	data, err := yaml.Marshal(&doc)
	if err != nil {
		return cfg, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err = dec.Decode(&cfg); err != nil {
		return cfg, err
	}
	if cfg.Name == "" {
		cfg.Name = "bothy"
	}
	if !Slug.MatchString(cfg.Name) {
		return cfg, errors.New("name must be a lowercase DNS label of up to 40 characters")
	}
	if len(cfg.Projects) == 0 {
		return cfg, errors.New("add at least one service under projects")
	}
	for _, projects := range []map[string]*Project{cfg.Projects, cfg.Jobs} {
		for n, p := range projects {
			if !Name.MatchString(n) || p == nil {
				return cfg, fmt.Errorf("invalid project or job %q", n)
			}
			if p.Repo != "" && (checkout || cfg.Jobs[n] != nil) {
				return cfg, fmt.Errorf("%s: repo is only supported for CLI projects", n)
			}
			if p.Ref != "" && p.Repo == "" {
				return cfg, fmt.Errorf("%s: ref requires repo", n)
			}
			if cfg.Jobs[n] != nil && cfg.Projects[n] != nil {
				return cfg, fmt.Errorf("duplicate job and project %s", n)
			}
		}
	}
	return cfg, nil
}

func resolvePath(base, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

func (c *Config) Resolve(o Options) error {
	base := filepath.Dir(o.File)
	if o.Checkout {
		base = "."
	}
	if o.Published && len(o.Services) > 0 {
		return errors.New("choose local services or --published")
	}
	for _, n := range o.Services {
		if c.Projects[n] == nil {
			return fmt.Errorf("unknown service %s", n)
		}
	}
	for n, members := range c.Profiles {
		if len(members) == 0 {
			return fmt.Errorf("empty profile %s", n)
		}
		for _, key := range members {
			if c.Projects[key] == nil && !(len(members) == 1 && key == "*") {
				return fmt.Errorf("invalid service for profile %s", n)
			}
		}
	}
	chosen := c.Profiles[o.Profile]
	if o.Profile != "" && chosen == nil {
		return fmt.Errorf("unknown profile %s", o.Profile)
	}
	for name, addon := range c.Addons {
		if !Name.MatchString(name) {
			return fmt.Errorf("invalid add-on %q", name)
		}
		builtin := slices.Contains(builtins, name)
		if addon.File != "" {
			if builtin || addon.Image != "" || addon.Overlay != "" || addon.Databases != nil || addon.Images != nil || addon.Patches != nil || addon.Env != nil || addon.Pod != nil || addon.Container != nil || addon.Ports != nil {
				return fmt.Errorf("%s: file must be the only custom add-on field", name)
			}
			data, err := os.ReadFile(resolvePath(base, addon.File))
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
		if defaults := Services[name]; defaults.Image != "" && addon.Image == "" && !o.Checkout {
			addon.preset = true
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
					if !slices.ContainsFunc(defaults.Ports, func(d Port) bool { return d.Port == port.Port }) || port.Protocol != "" && port.Protocol != "TCP" || (name == "kafka" && port.Port == 9092 && port.Local != 0) {
						return fmt.Errorf("%s: invalid preset port %d, see bothy addons", name, port.Port)
					}
				}
				// A host port override must not remove the internal service ports.
				for _, d := range defaults.Ports {
					if !slices.ContainsFunc(addon.Ports, func(p Port) bool { return p.Port == d.Port }) {
						addon.Ports = append(addon.Ports, Port{Port: d.Port})
					}
				}
			}
		}
		if !builtin && (o.Checkout || c.Projects[name] != nil || c.Jobs[name] != nil || addon.Image == "" || addon.File != "" || addon.Overlay != "" || addon.Patches != nil || addon.Images != nil || addon.Databases != nil) {
			return fmt.Errorf("invalid or conflicting add-on %s", name)
		}
		if name == "postgres" && addon.Databases != nil {
			if c.Databases != nil {
				return errors.New("define databases only once")
			}
			c.Databases = addon.Databases
		}
		addon.Overlay = resolvePath(base, addon.Overlay)
		c.Addons[name] = addon
	}
	for _, secrets := range []map[string]string{c.Secrets, c.AWS.Secrets} {
		for n, path := range secrets {
			secrets[n] = resolvePath(base, path)
		}
	}
	for _, n := range append(slices.Sorted(maps.Keys(c.Projects)), c.JobOrder...) {
		p, job := c.Jobs[n]
		if !job {
			p = c.Projects[n]
		}
		deploy := job || !o.Checkout
		if p.Deploy != nil {
			deploy = *p.Deploy
		}
		build := !job && !o.Checkout && p.Image == ""
		if p.Build != nil {
			build = *p.Build
		}
		if !job {
			if chosen != nil {
				deploy = chosen[0] == "*" || slices.Contains(chosen, n)
			}
			if o.Checkout && o.Published {
				deploy = true
			}
			choice := o.Sources[n]
			if len(o.Services) > 0 {
				choice = ""
				if slices.Contains(o.Services, n) {
					choice = "local"
					deploy = true
				} else if p.Image != "" {
					choice = "published"
				}
			}
			if choice != "" {
				build = choice == "local"
			}
			if o.Published {
				build = false
			}
		}
		p.Build, p.Deploy = &build, &deploy
		if p.Context == "" {
			p.Context = "."
			if !o.Checkout && !job && (p.Repo != "" || build && p.Image != "") {
				p.Context = "../" + n
			}
		}
		p.Context = resolvePath(base, p.Context)
		p.Overlay = resolvePath(base, p.Overlay)
		if p.Lambda != nil && p.Lambda.Artifact != nil {
			a := p.Lambda.Artifact
			a.Path = resolvePath(base, a.Path)
		}
		if p.Port != nil {
			if p.Ports != nil {
				return fmt.Errorf("%s: choose port or ports", n)
			}
			local := *p.Port
			if local < 1024 {
				local = 8080
			}
			p.Ports = []Port{{Port: *p.Port, Local: local}}
		}
		if p.HTTPPort != 0 && (job || !slices.ContainsFunc(p.Ports, func(port Port) bool {
			return port.Port == p.HTTPPort && port.Local > 0 && (port.Protocol == "" || port.Protocol == "TCP")
		})) {
			return fmt.Errorf("%s: httpPort must match a forwarded TCP service port", n)
		}
	}
	return nil
}
