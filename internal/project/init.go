// Package project initializes project files and discovers service checkouts.
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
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

// Init creates a project configuration without overwriting an existing file.
func Init(image, composeFile string, port int, addons, connect []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	projects, err := initialProjects(cwd, image, composeFile, port)
	if err != nil {
		return err
	}
	if composeFile != "" {
		fmt.Fprintln(os.Stdout, "Review imported environment values before committing bothy.yaml.")
	}
	if err = configureAddons(projects, addons, connect); err != nil {
		return err
	}
	document := map[string]any{"name": projectName(cwd), "projects": projects}
	if len(addons) > 0 {
		document["addons"] = addons
	}
	data, err := yaml.Marshal(document)
	if err != nil {
		return err
	}
	existing, err := checkout.InDirectory(cwd)
	if err != nil {
		return err
	}
	if existing != "" {
		return fmt.Errorf("configuration already exists at %s", existing)
	}
	const (
		directoryMode = 0700
		fileMode      = 0600
	)
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.Mkdir(".bothy", directoryMode); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := root.Lstat(".bothy")
	if err != nil || !info.IsDir() {
		return errors.New(".bothy must be a directory inside the project")
	}
	ignore, err := root.OpenFile(".bothy/.gitignore", os.O_CREATE|os.O_WRONLY|os.O_EXCL, fileMode)
	if err == nil {
		_, err = ignore.WriteString("*.local.yaml\n*.local.json\n*.kubeconfig\n")
		if err = errors.Join(err, ignore.Close()); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	f, err := root.OpenFile(checkout.DefaultFile, os.O_CREATE|os.O_WRONLY|os.O_EXCL, fileMode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Created .bothy/bothy.yaml. Review the services, then run bothy up.")
	return nil
}

func projectName(cwd string) string {
	const maxLength = 40
	base := strings.ToLower(filepath.Base(cwd))
	name := strings.Trim(regexp.MustCompile("[^a-z0-9]+").ReplaceAllString(base, "-"), "-")
	if len(name) > maxLength {
		name = strings.TrimRight(name[:maxLength], "-")
	}
	if !config.Slug.MatchString(name) {
		return "app"
	}
	return name
}

func initialProjects(dir, image, composeFile string, port int) (map[string]service, error) {
	if composeFile != "" {
		if image != "" || port != 0 {
			return nil, errors.New("choose --compose or --image/--port")
		}
		if !filepath.IsAbs(composeFile) {
			composeFile = filepath.Join(dir, composeFile)
		}
		return compose(dir, composeFile)
	}
	if image == "" {
		projects, err := dockerfileProjects(dir, port)
		if err != nil || len(projects) > 0 {
			return projects, err
		}
		image = "nginx:stable-alpine"
	}
	if port == 0 {
		port = 80
	}
	return map[string]service{"web": {Image: image, Port: port}}, nil
}

func dockerfileProjects(root string, port int) (map[string]service, error) {
	projects := map[string]service{}
	source := os.DirFS(root)
	files, err := fs.Glob(source, "*/Dockerfile")
	if err != nil {
		return nil, err
	}
	if f, err := fs.Stat(source, "Dockerfile"); err == nil && f.Mode().IsRegular() {
		files = []string{"Dockerfile"}
	}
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
			return nil, fmt.Errorf("cannot infer a unique service name from %s", dir)
		}
		data, err := fs.ReadFile(source, file)
		if err != nil {
			return nil, err
		}
		p := service{Context: dir, Port: port}
		if matches := expose.FindAllSubmatch(data, -1); len(matches) > 0 && port == 0 {
			p.Port, _ = strconv.Atoi(string(matches[len(matches)-1][1]))
			if p.Port < 1 || p.Port > 65535 {
				return nil, fmt.Errorf("invalid EXPOSE in %s", file)
			}
		}
		projects[id] = p
	}
	return projects, nil
}

func configureAddons(projects map[string]service, addons, connect []string) error {
	if len(connect) > 0 {
		if len(projects) != 1 {
			return errors.New("use --connect with a single project, or set connect on each project in bothy.yaml")
		}
		for id, p := range projects {
			p.Connect = connect
			cfg := config.Config{
				Projects: map[string]*config.Project{id: {Image: p.Image, Connect: connect, Env: p.Env}},
			}
			if err := cfg.Resolve(config.Options{File: "bothy.yaml"}); err != nil {
				return err
			}
			projects[id] = p
		}
	}
	seen := map[string]bool{}
	services := config.Services()
	for _, addon := range slices.Concat(addons, connect) {
		if _, ok := services[addon]; !ok {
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
	return nil
}
