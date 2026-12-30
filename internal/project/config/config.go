// Package config reads, merges and validates project settings before deployment.
package config

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/infrastructure"
)

// Name matches a project or Kubernetes resource name.
var Name = regexp.MustCompile("^[a-z]([-a-z0-9]{0,61}[a-z0-9])?$")

// Slug matches a short name used in cluster, environment and snapshot paths.
var Slug = regexp.MustCompile("^[a-z]([-a-z0-9]{0,38}[a-z0-9])?$")

// Builtins lists add-ons with bundled overlays or setup steps.
func Builtins() []string {
	return []string{
		"inotify",
		"sealed-secrets",
		"secrets",
		Postgres,
		"databases",
		Valkey,
		Unleash,
		Ministack,
		"aws-services",
		LGTM,
	}
}

type object = map[string]any

// TCP is the default service port protocol.
const TCP = "TCP"

// Port maps a service port to an optional local listener.
type Port struct {
	Port     int    `json:"port"`
	Local    int    `json:"localPort,omitempty" yaml:"localPort,omitempty"`
	Protocol string `json:"protocol,omitempty"  yaml:",omitempty"`
}

// DevPatch selects the container that receives development environment variables.
type DevPatch struct {
	Deployment string
	Container  string
}

// Project describes an application or prerequisite job. Nil switches inherit defaults.
type Project struct {
	DevPatch                                           *DevPatch `yaml:"devPatch"`
	Preview                                            *Preview
	Deploy, Build                                      *bool
	Repo, Ref                                          string
	HTTPPort                                           int `yaml:"httpPort"`
	Image, Tag, Context, Dockerfile, Overlay, Platform string
	Artifact                                           *ImageArtifact
	CGOMain                                            string              `yaml:"cgoMain"`
	BuildArgs                                          map[string]string   `yaml:"buildArgs"`
	BuildSecrets                                       []map[string]string `yaml:"buildSecrets"`
	Ko, Custom, Container, Pod                         object
	Env                                                map[string]string
	Port                                               *int
	Ports                                              []Port
	Lambda                                             *Function
	Helm                                               *Helm
	When, Connect                                      []string
}

// Addon customizes a managed service or defines a separate workload.
type Addon struct {
	Resources            *CloudResources
	Preset               bool `yaml:"-"`
	File, Overlay, Image string
	Databases            []string
	Images, Patches      []object
	Container, Pod       object
	Env                  map[string]string
	Ports                []Port
}

// Config holds the projects and infrastructure declared by one configuration file.
type Config struct {
	Compose        *compose.Spec
	inputDigest    [sha256.Size]byte `yaml:"-"`
	Infrastructure *infrastructure.Policy
	Imported       *Inventory `yaml:"-"`
	Name           string
	Projects       map[string]*Project
	Skaffold       map[string]Skaffold
	External       ExternalWorkloads
	Profiles       map[string][]string
	Jobs           map[string]*Project
	JobOrder       []string `yaml:"-"`
	Addons         map[string]Addon
	Flags          map[string]bool
	Secrets        map[string]string
	Databases      []string
	AWS            AWSConfig
	Connections    map[string]Connection
}

// Options selects projects, profiles and image sources for a command.
type Options struct {
	File, Profile       string
	ReviewRoot          string // Restrict local inputs to an approved checkout when set.
	Services            []string
	Published, Checkout bool
	Sources             map[string]string
	Enabled             map[string]bool
}

// Retain declaration order for prerequisite jobs. Local overrides replace lists
// and scalars, and merge only mappings.
func merge(base, patch *yaml.Node, parents ...string) {
	if base.Kind != yaml.MappingNode || patch.Kind != yaml.MappingNode {
		*base = *patch
		return
	}
	for i := 0; i < len(patch.Content); i += 2 {
		key, val := patch.Content[i], patch.Content[i+1]
		j := 0
		for ; j < len(base.Content); j += 2 {
			if base.Content[j].Value == key.Value {
				// A new preview link must not inherit another deployment's revision or audience.
				if len(parents) == 2 && parents[0] == "projects" && key.Value == "preview" {
					base.Content[j+1] = val
				} else {
					merge(base.Content[j+1], val, append(parents, key.Value)...)
				}
				break
			}
		}
		if j == len(base.Content) {
			base.Content = append(base.Content, key, val)
		}
	}
}

// Read decodes the file and its local overrides, preserving job order.
func Read(file string, checkout bool) (Config, error) {
	var cfg Config
	doc, err := readDocument(file, checkout)
	if err != nil {
		return cfg, err
	}
	if err = cfg.normalize(doc, checkout); err != nil {
		return cfg, err
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return cfg, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err = dec.Decode(&cfg); err != nil {
		return cfg, err
	}

	if cfg.Infrastructure != nil {
		cfg.inputDigest = sha256.Sum256(data)
	}
	if cfg.Compose != nil {
		if checkout {
			return cfg, errors.New("use Compose in a project configuration")
		}
		for i := 0; i < len(doc.Content); i += 2 {
			if !slices.Contains([]string{"name", "compose", "connections"}, doc.Content[i].Value) {
				return cfg, errors.New("use a separate configuration for Compose and Kubernetes projects")
			}
		}
	}
	err = cfg.validateProjects(checkout)
	return cfg, err
}

func readDocument(file string, checkout bool) (*yaml.Node, error) {
	var doc yaml.Node
	paths := []string{file}
	if !checkout {
		paths = append(paths, strings.TrimSuffix(file, filepath.Ext(file))+".local.yaml")
	}
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if i > 0 && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var node yaml.Node
		if err = yaml.Unmarshal(data, &node); err != nil {
			return nil, err
		}
		if i > 0 && len(node.Content) == 0 {
			continue
		}
		if len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
			return nil, fmt.Errorf("expected a mapping in %s", path)
		}
		if i == 0 {
			doc = *node.Content[0]
		} else {
			merge(&doc, node.Content[0])
		}
	}

	return &doc, nil
}

func (c *Config) normalize(doc *yaml.Node, checkout bool) error {
	for i := 0; i < len(doc.Content); i += 2 {
		key, val := doc.Content[i].Value, doc.Content[i+1]
		if key == "jobs" && val.Kind == yaml.MappingNode {
			for j := 0; j < len(val.Content); j += 2 {
				c.JobOrder = append(c.JobOrder, val.Content[j].Value)
			}
		}
		if key != "addons" || val.Kind != yaml.SequenceNode {
			continue
		}
		services := Services()
		builtins := Builtins()
		empty := map[string]object{}
		for _, n := range val.Content {
			if !slices.Contains(builtins, n.Value) && (services[n.Value].Image == "" || checkout) {
				return fmt.Errorf("unknown add-on %q", n.Value)
			}
			empty[n.Value] = object{}
		}
		if err := val.Encode(empty); err != nil {
			return err
		}
	}

	return nil
}

func (c *Config) validateProjects(checkout bool) error {
	if c.Name == "" {
		c.Name = "bothy"
	}
	if !Slug.MatchString(c.Name) {
		return errors.New("name must be a lowercase DNS label of up to 40 characters")
	}
	if c.Compose != nil {
		return c.composeConnections()
	}
	if len(c.Projects) == 0 && (checkout || len(c.Skaffold) == 0) {
		return errors.New("add at least one service under projects")
	}
	if err := c.validateExternal(checkout); err != nil {
		return err
	}
	if err := c.validateSources(c.Projects, checkout); err != nil {
		return err
	}
	return c.validateSources(c.Jobs, checkout)
}

func (c *Config) validateSources(projects map[string]*Project, checkout bool) error {
	for n, p := range projects {
		if !Name.MatchString(n) || p == nil {
			return fmt.Errorf("invalid project or job %q", n)
		}
		if p.Repo != "" && (checkout || c.Jobs[n] != nil) {
			return fmt.Errorf("%s: repo is only supported for CLI projects", n)
		}
		if err := p.Preview.validate(checkout || c.Jobs[n] != nil); err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		if p.Ref != "" && p.Repo == "" {
			return fmt.Errorf("%s: ref requires repo", n)
		}
		if c.Jobs[n] != nil && c.Projects[n] != nil {
			return fmt.Errorf("duplicate job and project %s", n)
		}
	}

	return nil
}

// ResolvePath keeps empty and absolute paths and resolves relative paths against base.
func ResolvePath(base, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

// Resolve validates the configuration and applies source, path and service defaults in place.
func (c *Config) Resolve(o Options) error {
	if err := c.loadInfrastructure(o); err != nil {
		return fmt.Errorf("%w: %w", ErrInfrastructure, err)
	}
	base := checkout.Root(o.File)
	if o.Checkout {
		base = "."
	}
	if err := c.validateSelection(o); err != nil {
		return err
	}
	addons := addonResolver{cfg: c, checkout: o.Checkout, services: Services(), connected: map[string]bool{}}
	if err := addons.registerConnections(); err != nil {
		return err
	}
	artifacts := buildResults{}
	for _, n := range append(slices.Sorted(maps.Keys(c.Projects)), c.JobOrder...) {
		p, job := c.Jobs[n]
		if !job {
			p = c.Projects[n]
		}
		build, deploy, err := c.selection(n, p, job, o)
		if err != nil {
			return err
		}
		jobOrCheckout := job || o.Checkout
		p.Build, p.Deploy = &build, &deploy
		if err := p.resolveImage(base, o.ReviewRoot, artifacts); err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		if err := p.validateDeployment(n, base, jobOrCheckout); err != nil {
			return err
		}
		p.resolvePaths(n, base, jobOrCheckout)
		if err := p.resolvePorts(n, job); err != nil {
			return err
		}
		if err := addons.connect(n, p); err != nil {
			return err
		}
	}
	if err := c.resolveInputs(o.ReviewRoot, base); err != nil {
		return err
	}
	return addons.resolve(base)
}

func (p *Project) validateDeployment(name, base string, jobOrCheckout bool) error {
	if patch := p.DevPatch; patch != nil {
		if jobOrCheckout || (p.Overlay == "") == (p.Helm == nil) || p.Lambda != nil {
			return fmt.Errorf("%s: devPatch requires a Kustomize overlay or Helm chart", name)
		}
		deployment := name
		if p.Helm != nil {
			deployment = p.Helm.Deployment
		}
		if patch.Deployment != deployment || !Name.MatchString(deployment) || !Name.MatchString(patch.Container) {
			return fmt.Errorf("%s: target the configured Deployment and a named container in devPatch", name)
		}
		if p.Container != nil || p.Pod != nil || len(p.Env)+len(p.Connect) == 0 {
			return fmt.Errorf(
				"%s: use env or connect with devPatch and keep pod and container settings in the overlay",
				name,
			)
		}
	}
	return p.resolveHelm(name, base, jobOrCheckout)
}

func (c *Config) validateSelection(o Options) error {
	switch {
	case c.Compose != nil:
		return errors.New("use bothy plan to review this Compose workspace")
	case len(c.Projects) == 0 && len(c.Skaffold) > 0:
		return errors.New("use bothy skaffold plan NAME for a standalone Skaffold configuration")
	case o.Published && len(o.Services) > 0:
		return errors.New("choose local services or --published")
	}
	for _, n := range o.Services {
		if err := c.External.RequireManaged(n); err != nil {
			return err
		}
		if c.Projects[n] == nil {
			return fmt.Errorf("unknown service %s", n)
		}
	}
	for n, members := range c.Profiles {
		if len(members) == 0 {
			return fmt.Errorf("empty profile %s", n)
		}
		for _, key := range members {
			wildcard := slices.Equal(members, []string{"*"})
			if !wildcard && c.Projects[key] == nil {
				return fmt.Errorf("invalid service for profile %s", n)
			}
		}
	}
	chosen := c.Profiles[o.Profile]
	if o.Profile != "" && chosen == nil {
		return fmt.Errorf("unknown profile %s", o.Profile)
	}

	return nil
}

// DefaultDeploy reports the project's selection before workspace switches and
// named dev targets are applied. Call it before Resolve changes the project.
func (c *Config) DefaultDeploy(n string, o Options) bool {
	p := c.Projects[n]
	if p == nil {
		return false
	}
	if o.Checkout && o.Published {
		return true
	}
	if chosen := c.Profiles[o.Profile]; len(chosen) > 0 {
		return chosen[0] == "*" || slices.Contains(chosen, n)
	}
	if p.Deploy != nil {
		return *p.Deploy
	}
	return !o.Checkout
}

func (c *Config) selection(n string, p *Project, job bool, o Options) (bool, bool, error) {
	if job {
		deploy := p.Deploy == nil || *p.Deploy
		if p.When != nil {
			deploy = deploy && slices.ContainsFunc(p.When, func(name string) bool {
				app := c.Projects[name]
				return app != nil && *app.Deploy
			})
		}
		return deploy && p.Build != nil && *p.Build, deploy, nil
	}
	deploy := c.DefaultDeploy(n, o)
	if enabled, ok := o.Enabled[n]; ok {
		deploy = enabled
	}
	selected := slices.Contains(o.Services, n)
	if !deploy && !selected {
		return false, false, nil
	}
	if source := o.Sources[n]; source != "" && !o.Published && len(o.Services) == 0 {
		if err := c.ValidateSource(n, source); err != nil {
			return false, false, fmt.Errorf("%w or run bothy use default %s", err, n)
		}
		return source == "local", true, nil
	}
	return p.localBuild(o, selected), true, nil
}

// ValidateSource checks a source preference before path and build defaults are applied.
func (c *Config) ValidateSource(name, source string) error {
	if err := c.External.RequireManaged(name); err != nil {
		return err
	}
	p := c.Projects[name]
	if p == nil {
		return fmt.Errorf("unknown service %s", name)
	}
	if source == "local" && p.chartOnly() {
		return fmt.Errorf("%s: chart has no local build, set context to the application directory", name)
	}
	return nil
}

func (p *Project) chartOnly() bool {
	return p.Helm != nil && p.Context == "" && p.Repo == "" && p.Dockerfile == "" &&
		p.Ko == nil && p.Custom == nil && p.CGOMain == "" && (p.Build == nil || !*p.Build)
}

func (p *Project) localBuild(o Options, selected bool) bool {
	if o.Published {
		return false
	}
	switch {
	case selected:
		return !p.chartOnly()
	case len(o.Services) > 0 && (p.Image != "" || p.Artifact != nil):
		return false
	case p.Build != nil:
		return *p.Build
	default:
		return !o.Checkout && p.Image == "" && p.Artifact == nil && !p.chartOnly()
	}
}

func (p *Project) resolvePaths(n, base string, jobOrCheckout bool) {
	if p.Context == "" {
		p.Context = "."
		if !jobOrCheckout && (p.Repo != "" || *p.Build && (p.Image != "" || p.Artifact != nil)) {
			p.Context = "../" + n
		}
	}
	p.Context = ResolvePath(base, p.Context)
	p.Overlay = ResolvePath(base, p.Overlay)
	if p.Lambda != nil && p.Lambda.Artifact != nil {
		a := p.Lambda.Artifact
		a.Path = ResolvePath(base, a.Path)
	}
}

func (p *Project) resolvePorts(n string, job bool) error {
	if p.Port != nil {
		if p.Ports != nil {
			return fmt.Errorf("%s: choose port or ports", n)
		}
		local := *p.Port
		const firstUnprivilegedPort = 1024
		if local < firstUnprivilegedPort {
			local = 8080
		}
		p.Ports = []Port{{Port: *p.Port, Local: local}}
	}
	if p.HTTPPort != 0 && (job || !slices.ContainsFunc(p.Ports, func(port Port) bool {
		return port.Port == p.HTTPPort && port.Local > 0 && (port.Protocol == "" || port.Protocol == TCP)
	})) {
		return fmt.Errorf("%s: httpPort must match a forwarded TCP service port", n)
	}

	return nil
}
