package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/craigh33/bothy/internal/addons/postgres"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/project/infrastructure"
	"github.com/craigh33/bothy/internal/workspace"
)

// Plan binds reviewed inputs to one workspace. Its arguments are not editable after preparation.
type Plan struct {
	tool              Tool
	values            map[string]string
	target            workspace.Workspace
	initDir           string
	args              []string
	change            *workspace.Transition
	settings          *settingsPlan
	infra             *infrastructure.Review
	file, environment string
	port              int
}

// Confirmation returns the warning a client must show before requesting consent.
func (p *Plan) Confirmation() string { return p.tool.Confirm }

// Value returns the effective input shown during confirmation, including defaults.
func (p *Plan) Value(key string) string { return p.values[key] }

// Project resolves a project and an optional environment without launching it.
func Project(home, file, environment string) (workspace.Workspace, error) {
	var w workspace.Workspace
	path, err := filepath.Abs(file)
	if err != nil {
		return w, err
	}
	if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
		path, err = checkout.InDirectory(path)
		if err != nil {
			return w, err
		}
		if path == "" {
			return w, errors.New("choose a project folder containing .bothy/bothy.yaml or bothy.yaml")
		}
	}
	if w.File, err = filepath.EvalSymlinks(path); err != nil {
		return w, err
	}
	if w.State.Environment, err = workspace.Environment(environment); err != nil {
		return w, err
	}
	cfg, err := config.Read(w.File, false)
	if err != nil {
		return w, err
	}
	w.Home = home
	w.State.Name = cfg.Name
	return Open(w)
}

// Prepare validates a tool and its input against the same catalog used by clients.
func Prepare(w workspace.Workspace, id string, values map[string]string) (Plan, error) {
	catalog := Tools(w, "")
	i := slices.IndexFunc(catalog, func(tool Tool) bool { return tool.ID == id })
	if i < 0 {
		return Plan{}, errors.New("unavailable operation, open the target workspace first")
	}
	p := Plan{tool: catalog[i], target: w}
	v := map[string]string{}
	for _, f := range p.tool.Fields {
		value, ok := values[f.Key]
		if !ok {
			value = f.Default
		}
		value = strings.TrimSpace(value)
		if value == "" && f.Required {
			return Plan{}, fmt.Errorf("%s is required", f.Label)
		}
		if len(f.Choices) > 0 {
			if value == "" {
				value = f.Choices[0]
			}
			if !slices.Contains(f.Choices, value) {
				return Plan{}, fmt.Errorf("invalid %s", f.Label)
			}
		}
		v[f.Key] = value
	}
	p.values = v
	if err := p.build(v); err != nil {
		return Plan{}, err
	}
	return p, nil
}

func (p *Plan) build(v map[string]string) error {
	id := p.tool.ID
	switch id {
	case OpenProject:
		p.file, p.environment = v[fileField], v["environment"]
		return nil
	case Init:
		dir, err := filepath.Abs(v[directoryField])
		if err != nil {
			return err
		}
		p.initDir, p.file = dir, filepath.Join(dir, checkout.DefaultFile)
		p.args = []string{Init}
		p.flags(v, imageField, portField, "compose", addons, "connect")
		return nil
	case Proxy:
		port, err := strconv.Atoi(v[portField])
		if err != nil || port < 1 || port > 65535 {
			return errors.New("port must be between 1 and 65535")
		}
		p.port = port
		return nil
	case "providers", "list", addons, "version":
		p.args = []string{id}
		p.flags(v, "provider")
		return nil
	}
	w := p.target
	if w.File == "" || w.Namespace != "bothy-"+workspace.ID(w.File, w.State.Environment) {
		return errors.New("invalid workspace target")
	}
	p.args = []string{id}
	if w.State.Namespace != "" {
		p.args = append(p.args, "-w", w.Owner)
	} else {
		p.args = append(p.args, "-f", w.File)
		if w.State.Environment != "" {
			p.args = append(p.args, "-e", w.State.Environment)
		}
	}
	switch id {
	case "plan":
		p.flags(v, profileField)
		return nil
	case importInfra, undoInfra:
		review, err := config.ReviewInfrastructure(w.File, v[inputField], "")
		p.infra = &review
		return err
	case exportPreset, importPreset, undoPreset:
		return p.prepareSettings(v)
	case Up, Dev, doctor, render:
		return p.launch(v)
	case Seed, Restore, SnapshotDB, Snapshots, Connect:
		return p.database(v)
	case Source, discover, reset, servicesField:
		return p.projects(v)
	}
	return p.inspect(v)
}

func (p *Plan) flags(v map[string]string, names ...string) {
	for _, key := range names {
		if value := v[key]; value != "" {
			p.args = append(p.args, "--"+key+"="+value)
		}
	}
}

func projects(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	names := strings.Split(raw, ",")
	for i, name := range names {
		names[i] = strings.TrimSpace(name)
		if !config.Name.MatchString(names[i]) {
			return nil, errors.New("enter comma-separated project names")
		}
	}
	return names, nil
}

func (p *Plan) launch(v map[string]string) error {
	if p.tool.ID == doctor || p.tool.ID == render {
		p.flags(v, profileField, runtimeField, "cluster", "context", "kubeconfig", "registry")
		if v[Published] == yes {
			p.args = append(p.args, "--published")
		}
		return nil
	}
	services, err := projects(v[servicesField])
	if err != nil {
		return err
	}
	if err = p.target.RequireManaged(services...); err != nil {
		return err
	}
	if len(services) > 0 && v[Published] == yes {
		return errors.New("choose local projects or published images")
	}
	action := workspace.Start
	if p.tool.ID == Dev {
		action = workspace.Develop
	}
	p.change = &workspace.Transition{
		Action:    action,
		State:     p.target.State,
		Namespace: p.target.Namespace,
		File:      p.target.File,
		Launch: &workspace.LaunchOptions{
			Services:    services,
			Profile:     v[profileField],
			Published:   v[Published] == yes,
			WatchConfig: v["watch-config"] == yes,
			Target: cluster.Options{
				Runtime:    v[runtimeField],
				Cluster:    v["cluster"],
				Context:    v["context"],
				Kubeconfig: v["kubeconfig"],
				Registry:   v["registry"],
			},
		},
	}
	return nil
}

func (p *Plan) projects(v map[string]string) error {
	names, err := projects(v[servicesField])
	if err != nil {
		return err
	}
	if err = p.target.RequireManaged(names...); err != nil {
		return err
	}
	switch p.tool.ID {
	case Source:
		p.args = append(p.args, v[Mode])
	case discover:
		if v["clone"] == yes {
			p.tool.Confirm = "Clone missing repositories from trusted configuration?"
			p.args = append(p.args, "--clone")
		}
	case reset:
		p.args[0] = servicesField
		p.args = append(p.args, "--reset")
	case servicesField:
		p.flags(v, profileField)
	}
	p.args = append(p.args, names...)
	return nil
}

func (p *Plan) database(v map[string]string) error {
	id, db := p.tool.ID, v["database"]
	if id != Snapshots {
		if err := p.target.RequireManaged(v[Service]); err != nil {
			return err
		}
	}
	if db == "" {
		db = postgres.DefaultDatabase(v[Service])
		v["database"] = db
	}
	if !postgres.DatabaseName.MatchString(db) {
		return errors.New("invalid database name")
	}
	p.args[0] = "db"
	p.args = append(p.args, id, db)
	if v[nameField] != "" && !config.Slug.MatchString(v[nameField]) {
		return errors.New("use a lowercase snapshot name up to 40 characters with letters, digits or hyphens")
	}
	if v[nameField] != "" && (v[inputField] != "" || v[outputField] != "") {
		return errors.New("choose a snapshot name or file")
	}
	if id == Restore {
		if v[nameField] == "" && (v["from"] != "" || v[inputField] == "") {
			return errors.New("provide a snapshot name or input archive, use a name with --from")
		}
		p.args = append(p.args, "--replace")
	}
	p.flags(v, Service, nameField, "from", inputField, outputField)
	return nil
}

func (p *Plan) inspect(v map[string]string) error {
	if p.tool.ID == Listen {
		p.args = append(p.args, "--once", "--", v[Service])
		return nil
	}
	if p.tool.ID == Invoke || p.tool.ID == Publish {
		if !filepath.IsLocal(v[inputField]) {
			return errors.New("choose a fixture inside the project")
		}
		p.args = append(p.args, "--", v[Service], v[inputField])
		return nil
	}

	if name := v[Service]; name != "" {
		if !config.Name.MatchString(name) {
			return errors.New("invalid service name")
		}
		if err := p.target.RequireManaged(name); err != nil {
			return err
		}
		p.args = append(p.args, name)
	}
	switch p.tool.ID {
	case repair:
		p.args[0] = "ports"
		p.args = append(p.args, "--repair")
	case "status":
		p.args = append(p.args, "--pods")
	case events:
		if v["warnings"] == yes {
			p.args = append(p.args, "--warnings")
		}
	case logs, Follow:
		p.args[0] = logs
		p.flags(v, "tail")
		if p.tool.ID == logs {
			p.args = append(p.args, "--follow=false")
		}
		if v["previous"] == yes {
			p.args = append(p.args, "--previous")
		}
	}
	return nil
}
