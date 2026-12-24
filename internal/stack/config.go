package stack

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
	"golang.org/x/mod/semver"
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
	Helm                                               *Helm
	When, Connect                                      []string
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
	for _, secrets := range []map[string]string{c.Secrets, c.AWS.Secrets} {
		for n, path := range secrets {
			secrets[n] = resolvePath(base, path)
		}
	}
	connected := map[string]bool{}
	for _, n := range append(slices.Sorted(maps.Keys(c.Projects)), c.JobOrder...) {
		p, job := c.Jobs[n]
		if !job {
			p = c.Projects[n]
		}
		deploy := job || !o.Checkout
		if p.Deploy != nil {
			deploy = *p.Deploy
		}
		chartOnly := p.Helm != nil && p.Context == "" && p.Repo == "" && p.Dockerfile == "" && p.Ko == nil && p.Custom == nil && p.CGOMain == "" && (p.Build == nil || !*p.Build)
		build := !job && !o.Checkout && p.Image == "" && !chartOnly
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
					if !chartOnly {
						choice = "local"
					}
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
		if job && p.When != nil {
			deploy = deploy && slices.ContainsFunc(p.When, func(name string) bool {
				app := c.Projects[name]
				return app != nil && *app.Deploy
			})
		}
		if h := p.Helm; h != nil {
			if job || o.Checkout {
				return fmt.Errorf("%s: helm is only supported for projects in bothy.yaml", n)
			}
			if p.Overlay != "" || p.Lambda != nil || p.Platform != "" {
				return fmt.Errorf("%s: helm cannot be combined with overlay, lambda or platform", n)
			}
			if p.Env != nil || p.Pod != nil || p.Container != nil || len(p.Connect) > 0 {
				return fmt.Errorf("%s: configure env, pod, container and connections in helm.values", n)
			}
			if h.Chart == "" {
				return fmt.Errorf("%s: helm.chart is required", n)
			}
			if h.Release == "" {
				h.Release = n
			}
			if !Name.MatchString(h.Release) || len(h.Release) > 53 {
				return fmt.Errorf("%s: helm.release must be a lowercase DNS label up to 53 characters", n)
			}
			if h.ImageKey != "" && (h.RepositoryKey != "" || h.TagKey != "") {
				return fmt.Errorf("%s: use helm.imageKey or separate helm.repositoryKey and helm.tagKey", n)
			}
			if h.ImageKey == "" {
				if h.RepositoryKey == "" {
					h.RepositoryKey = "image.repository"
				}
				if h.TagKey == "" {
					h.TagKey = "image.tag"
				}
				if h.TagKey == h.RepositoryKey {
					return fmt.Errorf("%s: helm.tagKey and helm.repositoryKey must differ", n)
				}
			}
			for _, key := range []string{h.ImageKey, h.RepositoryKey, h.TagKey} {
				if key != "" && !helmKey.MatchString(key) {
					return fmt.Errorf("%s: invalid helm image value key %q", n, key)
				}
			}
			if p.Tag != "" && p.Image == "" {
				return fmt.Errorf("%s: tag requires image", n)
			}
			if h.Repo == "" && h.Version == "" && !strings.Contains(h.Chart, "://") {
				h.Chart = resolvePath(base, h.Chart)
			} else {
				// Helm accepts ranges and abbreviated versions. Bothy requires an exact pin.
				v := "v" + strings.TrimPrefix(h.Version, "v")
				if semver.Canonical(v)+semver.Build(v) != v {
					return fmt.Errorf("%s: set helm.version to an exact chart version such as 1.2.3", n)
				}
				source := h.Chart
				if h.Repo != "" {
					if !chartName.MatchString(h.Chart) {
						return fmt.Errorf("%s: helm.repo requires a bare chart name in helm.chart", n)
					}
					source = h.Repo
				}
				u, err := url.Parse(source)
				if err != nil || u.User != nil || strings.ContainsAny(source, "?#") {
					return fmt.Errorf("%s: use a Helm source without credentials, query or fragment", n)
				}
				switch {
				case h.Repo != "":
					if u.Scheme != "https" || u.Hostname() == "" {
						return fmt.Errorf("%s: helm.repo must be an HTTPS repository URL", n)
					}
				case u.Scheme == "oci":
					if u.Hostname() == "" || !chartPath.MatchString(strings.TrimPrefix(u.Path, "/")) {
						return fmt.Errorf("%s: use oci://registry/path/chart in helm.chart and put the version in helm.version", n)
					}
				case u.Scheme == "https":
					if u.Hostname() == "" || !strings.HasSuffix(u.Path, ".tgz") {
						return fmt.Errorf("%s: use an HTTPS chart .tgz URL or set helm.repo and a chart name", n)
					}
				default:
					alias, chart, ok := strings.Cut(h.Chart, "/")
					if !ok || !chartName.MatchString(alias) || !chartName.MatchString(chart) {
						return fmt.Errorf("%s: helm.version requires a remote chart, use helm.repo, alias/chart, an HTTPS .tgz URL or oci://", n)
					}
				}
			}
			for i, path := range h.Values {
				if path == "" || strings.Contains(path, "://") {
					return fmt.Errorf("%s: helm.values[%d] must be a local file", n, i)
				}
				h.Values[i] = resolvePath(base, path)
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
		if len(p.Connect) == 0 {
			continue
		}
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
			if !ok || (o.Checkout && service.Image != "") {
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
			if a.File != "" || a.Overlay != "" || a.Image != "" && !a.preset {
				return fmt.Errorf("%s: connect requires the built-in %s service", n, name)
			}
			if !deploy {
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
			}
			// Keep the internal ports needed by apps even if host forwarding is disabled.
			if defaults.Secret != "" || name == "kafka" || connected[name] {
				for _, d := range defaults.Ports {
					if !slices.ContainsFunc(addon.Ports, func(p Port) bool { return p.Port == d.Port && (p.Protocol == "" || p.Protocol == "TCP") }) {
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
	return nil
}
