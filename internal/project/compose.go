package project

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/config"
)

type composeService struct {
	Image               string
	Build               yaml.Node
	Ports               []string
	Command, Entrypoint []any
	Environment         map[string]any
}

func compose(path string) (map[string]service, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Version, Name string
		Services      map[string]composeService
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err = dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("unsupported Compose settings: %w", err)
	}
	if len(cfg.Services) == 0 {
		return nil, errors.New("expected a Compose services mapping")
	}
	portRE := regexp.MustCompile(`^(?:(?:127\.0\.0\.1:)?([0-9]+):)?([0-9]+)(?:/tcp)?$`)
	projects := map[string]service{}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	for name, s := range cfg.Services {
		if !config.Name.MatchString(name) {
			return nil, fmt.Errorf("invalid service name %q", name)
		}
		raw, err := yaml.Marshal(s)
		if err != nil {
			return nil, err
		}
		if bytes.ContainsRune(raw, '$') {
			return nil, fmt.Errorf("%s: remove Compose interpolation and configure secrets separately", name)
		}
		p := service{Image: s.Image, Container: map[string][]string{}, Env: map[string]string{}}
		if err = p.composeBuild(name, path, cwd, s.Build); err != nil {
			return nil, err
		}
		if err = p.composeContainer(name, s); err != nil {
			return nil, err
		}
		if err = p.composePorts(name, s.Ports, portRE); err != nil {
			return nil, err
		}
		projects[name] = p
	}
	return projects, nil
}

func (p *service) composeBuild(name, path, cwd string, node yaml.Node) error {
	if node.Kind == 0 {
		if p.Image == "" {
			return fmt.Errorf("%s: supply an image or a build context", name)
		}
		return nil
	}
	var build struct{ Context, Dockerfile string }
	if node.Kind == yaml.ScalarNode {
		build.Context = node.Value
	} else {
		b, err := yaml.Marshal(node)
		if err != nil {
			return err
		}
		d := yaml.NewDecoder(bytes.NewReader(b))
		d.KnownFields(true)
		if err = d.Decode(&build); err != nil {
			return err
		}
	}
	dir := build.Context
	if strings.Contains(dir, "://") || strings.HasPrefix(dir, "git@") || strings.HasPrefix(dir, "~") {
		return fmt.Errorf("%s: use a local build context", name)
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(filepath.Dir(path), dir)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	p.Context, err = filepath.Rel(cwd, dir)
	if err != nil {
		return err
	}
	p.Build, p.Dockerfile = true, build.Dockerfile
	return nil
}

func (p *service) composeContainer(name string, s composeService) error {
	for k, v := range s.Environment {
		literal, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s: use literal environment strings", name)
		}
		p.Env[k] = literal
	}
	for k, args := range map[string][]any{"command": s.Entrypoint, "args": s.Command} {
		if args != nil && len(args) == 0 {
			return fmt.Errorf("%s: empty command", name)
		}
		for _, a := range args {
			arg, ok := a.(string)
			if !ok {
				return fmt.Errorf("%s: use list of strings", name)
			}
			p.Container[k] = append(p.Container[k], arg)
		}
	}
	return nil
}

func (p *service) composePorts(name string, specs []string, pattern *regexp.Regexp) error {
	for _, spec := range specs {
		m := pattern.FindStringSubmatch(spec)
		if m == nil {
			return fmt.Errorf("%s: expected TCP port or HOST_PORT:PORT", name)
		}
		if m[1] == "" {
			m[1] = m[2]
		}
		host, _ := strconv.Atoi(m[1])
		port, _ := strconv.Atoi(m[2])
		if host < 1 || host > 65535 || port < 1 || port > 65535 {
			return fmt.Errorf("%s: invalid port", name)
		}
		p.Ports = append(p.Ports, config.Port{Port: port, Local: host})
	}
	return nil
}
