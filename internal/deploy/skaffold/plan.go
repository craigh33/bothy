// Package skaffold runs opt-in team pipelines independently of Bothy workspaces.
package skaffold

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
)

// Plan contains public names and execution scope, never hook arguments or manifest contents.
type Plan struct {
	config.Skaffold

	Name         string   `json:"name"`
	Dependencies []string `json:"dependencies"`
	Hooks        []string `json:"hooks"`
	Resources    []string `json:"resources"`
	Forwards     []string `json:"forwards"`
	Builds       []Build  `json:"builds,omitempty"`
	dir          string
	raw          []byte
	digest       [sha256.Size]byte
}

type module struct {
	Version   string `yaml:"apiVersion"`
	Kind      string
	Metadata  struct{ Name string }
	Requires  []struct{ Configs []string }
	Build     *buildSpec
	Manifests struct {
		Raw []string `yaml:"rawYaml"`
	}
	Deploy struct {
		Kubectl *struct {
			Hooks struct{ Before, After []hook }
		}
	}
	Forwards []forward `yaml:"portForward"`
	Profiles []struct {
		Name     string
		Forwards []forward `yaml:"portForward"`
	}
}

type hook struct {
	Host struct{ Command []string }
}

type forward struct {
	Type               string `yaml:"resourceType"`
	Name               string `yaml:"resourceName"`
	Port               int
	Local              int `yaml:"localPort"`
	Address, Namespace string
}

// Preview resolves a named, explicit selection without executing Skaffold or reading kubeconfig.
func Preview(file, name string) (Plan, error) {
	cfg, err := config.Read(file, false)
	if err != nil {
		return Plan{}, errors.New("cannot read bothy.yaml, check project settings and local overrides")
	}
	p := Plan{
		Skaffold:     cfg.Skaffold[name],
		Name:         name,
		Dependencies: []string{},
		Hooks:        []string{},
		Resources:    []string{},
		Forwards:     []string{},
	}
	if err = p.validate(); err != nil {
		return Plan{}, err
	}
	base := checkout.Root(file)
	data, err := localFile(base, p.File)
	if err != nil {
		return Plan{}, err
	}
	p.dir = filepath.Dir(filepath.Join(base, p.File))
	p.raw = data
	modules, err := decode(data)
	if err != nil {
		return Plan{}, err
	}
	sum := sha256.New()
	sum.Write(data)
	if err = p.resolve(modules, sum); err != nil {
		return Plan{}, err
	}
	if err = json.NewEncoder(sum).Encode(p); err != nil {
		return Plan{}, err
	}
	copy(p.digest[:], sum.Sum(nil))
	return p, nil
}

func (p *Plan) validate() error {
	contextName := regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,252}$`)
	if !config.Name.MatchString(p.Name) || p.File == "" || len(p.Modules) == 0 || !contextName.MatchString(p.Context) ||
		strings.Contains(p.Context, "://") {
		return errors.New("choose a named Skaffold config with file, modules, context and namespace")
	}
	if !config.Name.MatchString(p.Namespace) || p.Namespace == "default" || strings.HasPrefix(p.Namespace, "bothy-") ||
		strings.HasPrefix(p.Namespace, "kube-") {
		return errors.New("select a dedicated team namespace outside system and Bothy workspaces")
	}
	if p.Profile != "" && !config.Name.MatchString(p.Profile) {
		return errors.New("choose one named Skaffold profile")
	}
	for i, name := range p.Modules {
		if !config.Name.MatchString(name) || slices.Contains(p.Modules[:i], name) {
			return errors.New("choose distinct named Skaffold modules")
		}
	}
	return nil
}

func localFile(base, file string) ([]byte, error) {
	if !filepath.IsLocal(file) || file != filepath.Clean(file) || strings.ContainsAny(file, "*?[]{}:$") ||
		strings.HasPrefix(file, ".git/") {
		return nil, errors.New("use a literal local path beneath the configuration directory")
	}
	path := filepath.Join(base, file)
	if resolved, err := filepath.EvalSymlinks(path); err != nil || resolved != path {
		return nil, errors.New("expected a local file without symlinks")
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, errors.New("cannot open Skaffold directory")
	}
	defer root.Close()
	const limit = 4 << 20
	if info, err := root.Stat(file); err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("expected a regular file up to 4 MiB")
	}
	f, err := root.Open(file)
	if err != nil {
		return nil, errors.New("cannot open Skaffold input")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("cannot read Skaffold input up to 4 MiB")
	}
	return data, nil
}

func decode(data []byte) (map[string]module, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	mods := map[string]module{}
	for {
		var m module
		err := dec.Decode(&m)
		if errors.Is(err, io.EOF) {
			return mods, nil
		}
		if err != nil || m.Version != "skaffold/v4beta13" || m.Kind != "Config" || m.Deploy.Kubectl == nil ||
			len(m.Manifests.Raw) == 0 {
			return nil, errors.New(
				"expected skaffold/v4beta13 modules with rawYaml and kubectl, check supported fields",
			)
		}
		name := m.Metadata.Name
		if !config.Name.MatchString(name) || mods[name].Kind != "" {
			return nil, errors.New("expected unique module metadata.name values")
		}
		mods[name] = m
	}
}

func collect(name string, modules map[string]module, visiting map[string]bool, order *[]string) error {
	if slices.Contains(*order, name) {
		return nil
	}
	m, ok := modules[name]
	if !ok || visiting[name] {
		return errors.New("unknown or cyclic Skaffold module dependency")
	}
	visiting[name] = true
	for _, r := range m.Requires {
		if len(r.Configs) == 0 {
			return errors.New("requires must name dependencies in this file")
		}
		for _, dep := range r.Configs {
			if err := collect(dep, modules, visiting, order); err != nil {
				return err
			}
		}
	}
	visiting[name] = false
	*order = append(*order, name)
	return nil
}

func (p *Plan) inspect(name string, m module) (bool, error) {
	hooks := m.Deploy.Kubectl.Hooks
	for _, stage := range []struct {
		when  string
		items []hook
	}{{"before", hooks.Before}, {"after", hooks.After}} {
		for _, h := range stage.items {
			if len(h.Host.Command) == 0 {
				return false, errors.New("expected an explicit host hook command")
			}
			p.Hooks = append(p.Hooks, name+" "+stage.when+" deploy on host")
		}
	}
	forwards := m.Forwards
	active := false
	for _, profile := range m.Profiles {
		if !config.Name.MatchString(profile.Name) {
			return false, errors.New("invalid Skaffold profile name")
		}
		if profile.Name == p.Profile {
			if active || len(m.Forwards) > 0 {
				return false, errors.New("choose one explicit set of forwards per module")
			}
			active = true
			forwards = profile.Forwards
		}
	}
	for _, f := range forwards {
		if err := p.forward(f); err != nil {
			return false, err
		}
	}
	return active, nil
}

func (p *Plan) forward(f forward) error {
	const maxPort = 65535
	loopback := f.Address == "" || f.Address == "127.0.0.1"
	local := f.Namespace == "" || f.Namespace == p.Namespace
	if f.Type != "service" || !slices.Contains(p.Resources, "service/"+f.Name) || !loopback || !local ||
		f.Port < 1 || f.Port > maxPort || f.Local < 0 || f.Local > maxPort {
		return errors.New("only loopback forwards for selected Services in the team namespace are supported")
	}
	p.Forwards = append(p.Forwards, fmt.Sprintf("%s:%d", f.Name, f.Port))
	return nil
}

func (p *Plan) resources(data []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var out struct {
			Version  string `yaml:"apiVersion"`
			Kind     string
			Metadata struct {
				Name, Namespace string
				Labels          map[string]string
			}
		}
		err := dec.Decode(&out)
		if errors.Is(err, io.EOF) {
			return nil
		}
		version := map[string]string{"Deployment": "apps/v1", "Job": "batch/v1", "Service": "v1"}[out.Kind]
		if err != nil || version == "" || version != out.Version || !config.Name.MatchString(out.Metadata.Name) ||
			out.Metadata.Namespace != "" &&
				out.Metadata.Namespace != p.Namespace || out.Metadata.Labels["bothy.dev/workspace"] != "" {
			return errors.New("expected named Deployments, Jobs or Services in the team namespace")
		}
		key := strings.ToLower(out.Kind) + "/" + out.Metadata.Name
		if slices.Contains(p.Resources, key) {
			return errors.New("multiple team modules claim the same resource")
		}
		p.Resources = append(p.Resources, key)
	}
}

func (p *Plan) resolve(modules map[string]module, sum io.Writer) error {
	var order []string
	visiting := map[string]bool{}
	for _, n := range p.Modules {
		if err := collect(n, modules, visiting, &order); err != nil {
			return err
		}
	}

	profileFound := p.Profile == ""
	for _, n := range order {
		m := modules[n]
		if !slices.Contains(p.Modules, n) {
			p.Dependencies = append(p.Dependencies, n)
		}
		if m.Build != nil {
			if err := p.builds(n, m.Build, sum); err != nil {
				return err
			}
		}
		if err := p.manifests(m, sum); err != nil {
			return err
		}
		active, checkErr := p.inspect(n, m)
		if checkErr != nil {
			return checkErr
		}
		profileFound = profileFound || active
	}
	if !profileFound {
		return errors.New("the selected Skaffold profile does not exist in these modules")
	}

	return nil
}

func (p *Plan) manifests(m module, sum io.Writer) error {
	for _, manifest := range m.Manifests.Raw {
		raw, readErr := localFile(p.dir, manifest)
		if readErr != nil {
			return readErr
		}
		if _, err := sum.Write(raw); err != nil {
			return err
		}
		count := len(p.Resources)
		if err := p.resources(raw); err != nil {
			return err
		}
		if len(p.Resources) == count {
			return errors.New("empty team manifest")
		}
	}
	return nil
}
