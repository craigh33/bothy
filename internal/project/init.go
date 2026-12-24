// Package project initializes project files and discovers service checkouts.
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

type service struct {
	Connect    []string            `yaml:"connect,omitempty"`
	Image      string              `yaml:"image,omitempty"`
	Build      bool                `yaml:"build,omitempty"`
	Context    string              `yaml:"context,omitempty"`
	Dockerfile string              `yaml:"dockerfile,omitempty"`
	Env        map[string]string   `yaml:"env,omitempty"`
	Container  map[string][]string `yaml:"container,omitempty"`
	Ports      []config.Port       `yaml:"ports,omitempty"`
	Port       int                 `yaml:"port,omitempty"`
}

func compose(path string) (map[string]service, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Version, Name string
		Services      map[string]struct {
			Image               string
			Build               yaml.Node
			Ports               []string
			Command, Entrypoint []any
			Environment         map[string]any
		}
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
		if s.Build.Kind != 0 {
			var build struct{ Context, Dockerfile string }
			if s.Build.Kind == yaml.ScalarNode {
				build.Context = s.Build.Value
			} else {
				b, err := yaml.Marshal(s.Build)
				if err != nil {
					return nil, err
				}
				d := yaml.NewDecoder(bytes.NewReader(b))
				d.KnownFields(true)
				if err = d.Decode(&build); err != nil {
					return nil, err
				}
			}
			dir := build.Context
			if strings.Contains(dir, "://") || strings.HasPrefix(dir, "git@") || strings.HasPrefix(dir, "~") {
				return nil, fmt.Errorf("%s: use a local build context", name)
			}
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(filepath.Dir(path), dir)
			}
			dir, err = filepath.Abs(dir)
			if err != nil {
				return nil, err
			}
			p.Context, err = filepath.Rel(cwd, dir)
			if err != nil {
				return nil, err
			}
			p.Build, p.Dockerfile = true, build.Dockerfile
		}
		if !p.Build && p.Image == "" {
			return nil, fmt.Errorf("%s: supply an image or a build context", name)
		}
		for k, v := range s.Environment {
			literal, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("%s: use literal environment strings", name)
			}
			p.Env[k] = literal
		}
		for k, args := range map[string][]any{"command": s.Entrypoint, "args": s.Command} {
			if args != nil && len(args) == 0 {
				return nil, fmt.Errorf("%s: empty command", name)
			}
			for _, a := range args {
				arg, ok := a.(string)
				if !ok {
					return nil, fmt.Errorf("%s: use list of strings", name)
				}
				p.Container[k] = append(p.Container[k], arg)
			}
		}
		for _, spec := range s.Ports {
			m := portRE.FindStringSubmatch(spec)
			if m == nil {
				return nil, fmt.Errorf("%s: expected TCP port or HOST_PORT:PORT", name)
			}
			if m[1] == "" {
				m[1] = m[2]
			}
			host, _ := strconv.Atoi(m[1])
			port, _ := strconv.Atoi(m[2])
			if host < 1 || host > 65535 || port < 1 || port > 65535 {
				return nil, fmt.Errorf("%s: invalid port", name)
			}
			p.Ports = append(p.Ports, config.Port{Port: port, Local: host})
		}
		projects[name] = p
	}
	return projects, nil
}

// Init creates a project configuration without overwriting an existing file.
func Init(image, composeFile string, port int, addons, connect []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	name := strings.Trim(regexp.MustCompile("[^a-z0-9]+").ReplaceAllString(strings.ToLower(filepath.Base(cwd)), "-"), "-")
	if len(name) > 40 {
		name = strings.TrimRight(name[:40], "-")
	}
	if !config.Slug.MatchString(name) {
		name = "app"
	}
	projects := map[string]service{}
	files, err := filepath.Glob("*/Dockerfile")
	if err != nil {
		return err
	}
	if f, err := os.Stat("Dockerfile"); err == nil && f.Mode().IsRegular() {
		files = []string{"Dockerfile"}
	}
	switch {
	case composeFile != "":
		if image != "" || port != 0 {
			return errors.New("choose --compose or --image/--port")
		}
		projects, err = compose(composeFile)
		if err != nil {
			return err
		}
		fmt.Println("Review imported environment values before committing bothy.yaml.")
	case image == "":
		expose := regexp.MustCompile(`(?im)^\s*EXPOSE\s+([0-9]+)(?:/tcp)?(?:\s|$)`)
		for _, file := range files {
			if strings.HasPrefix(file, ".") {
				continue
			}
			dir := filepath.Dir(file)
			id := strings.ToLower(strings.ReplaceAll(dir, "_", "-"))
			if dir == "." {
				id = "app"
			}
			if !config.Name.MatchString(id) || projects[id].Context != "" {
				return fmt.Errorf("cannot infer a unique service name from %s", dir)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			p := service{Context: dir, Port: port}
			if matches := expose.FindAllSubmatch(data, -1); len(matches) > 0 && port == 0 {
				p.Port, _ = strconv.Atoi(string(matches[len(matches)-1][1]))
				if p.Port < 1 || p.Port > 65535 {
					return fmt.Errorf("invalid EXPOSE in %s", file)
				}
			}
			projects[id] = p
		}
	}
	if len(projects) == 0 {
		if image == "" {
			image = "nginx:stable-alpine"
		}
		if port == 0 {
			port = 80
		}
		projects["web"] = service{Image: image, Port: port}
	}
	if len(connect) > 0 {
		if len(projects) != 1 {
			return errors.New("use --connect with a single project, or set connect on each project in bothy.yaml")
		}
		for id, p := range projects {
			p.Connect = connect
			cfg := config.Config{Projects: map[string]*config.Project{id: {Image: p.Image, Connect: connect, Env: p.Env}}}
			if err := cfg.Resolve(config.Options{File: "bothy.yaml"}); err != nil {
				return err
			}
			projects[id] = p
		}
	}
	document := map[string]any{"name": name, "projects": projects}
	if len(addons) > 0 || len(connect) > 0 {
		seen := map[string]bool{}
		for _, addon := range append(addons, connect...) {
			if _, ok := config.Services[addon]; !ok {
				return fmt.Errorf("unknown service add-on %q, run bothy addons", addon)
			}
			if _, ok := projects[addon]; ok || seen[addon] {
				return fmt.Errorf("duplicate service %q", addon)
			}
			seen[addon] = true
		}
		if _, ok := projects["postgres"]; ok && seen["unleash"] {
			return errors.New("unleash requires the postgres add-on, which conflicts with project postgres")
		}
		if len(addons) > 0 {
			document["addons"] = addons
		}
	}
	data, err := yaml.Marshal(document)
	if err != nil {
		return err
	}
	f, err := os.OpenFile("bothy.yaml", os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	fmt.Println("Created bothy.yaml. Review the services, then run bothy up.")
	return nil
}
