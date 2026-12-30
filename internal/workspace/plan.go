package workspace

import (
	"cmp"
	"errors"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/compose"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/project/config"
)

const autoRuntime = "auto"

// LaunchPlan is an allowlist of information safe to show before running any project tools.
// Never embed the raw config, saved state or command arguments in this report.
type LaunchPlan struct {
	Resources map[string]*config.CloudResources `json:"resources,omitempty"`

	Compose        *compose.Plan            `json:"compose,omitempty"`
	Infrastructure *config.Inventory        `json:"infrastructure,omitempty"`
	Attempt        string                   `json:"attempt,omitempty"`
	NamespaceUID   string                   `json:"namespaceUID,omitempty"`
	Endpoints      []string                 `json:"endpoints,omitempty"`
	SchemaVersion  int                      `json:"schemaVersion"`
	Name           string                   `json:"name"`
	ID             string                   `json:"id"`
	Environment    string                   `json:"environment"`
	Profile        string                   `json:"profile,omitempty"`
	Runtime        string                   `json:"runtime"`
	Cluster        string                   `json:"cluster"`
	Namespace      string                   `json:"namespace"`
	SavedTarget    bool                     `json:"savedTarget"`
	Services       []ServiceSelection       `json:"services"`
	External       config.ExternalWorkloads `json:"external,omitempty"`
	Addons         []string                 `json:"addons"`
	Jobs           []string                 `json:"jobs"`
	Actions        []string                 `json:"actions"`
	Permissions    []string                 `json:"permissions"`
	Unknowns       []string                 `json:"unknowns"`
	MissingTools   []string                 `json:"missingTools"`
	Blockers       []string                 `json:"blockers"`
	SecretRefs     []string                 `json:"secretRefs,omitempty"`
}

// Preview reads the inputs of the next up without installing assets, probing a runtime,
// opening the kubeconfig, running a command or reserving a port.
func Preview(home, environment, namespace string, opt config.Options, target cluster.Options) (LaunchPlan, error) {
	if target.Attempt != "" {
		env, err := (cluster.Attempt{ID: target.Attempt}).Environment()
		if err != nil {
			return LaunchPlan{}, err
		}
		if (environment != "" && environment != env) || target.Context == "" ||
			target.Runtime != "" && target.Runtime != cluster.Existing {
			return LaunchPlan{}, errors.New("attempts require their own environment and an explicit Kubernetes context")
		}
		environment = env
	}
	w := Workspace{Home: home, File: opt.File}
	var plan LaunchPlan
	if err := w.Inspect(environment, namespace); err != nil {
		return plan, err
	}
	cfg, err := config.Read(w.File, false)
	if err != nil {
		// YAML decoding errors can contain literal values from local overrides.
		return plan, errors.New("cannot read project configuration, check the YAML and its local override")
	}
	if cfg.Compose != nil {
		return w.composePlan(cfg, opt, target)
	}
	opt.Enabled, err = w.ServiceOverrides()
	if err != nil {
		return plan, errors.New("cannot read saved service switches")
	}
	rows, err := w.resolveServices(&cfg, opt)
	if err != nil {
		if errors.Is(err, config.ErrImage) || errors.Is(err, config.ErrInfrastructure) {
			return plan, err
		}
		return plan, errors.New("cannot resolve project settings, check the profile, sources and connections")
	}
	plan = LaunchPlan{
		Resources:      cfg.LocalResources(),
		Infrastructure: cfg.Imported, SchemaVersion: 1, Name: cfg.Name, ID: w.Owner, Namespace: w.Namespace,
		Environment: cmp.Or(environment, defaultChoice), Profile: cmp.Or(opt.Profile, w.defaults.Current.Profile),
		Services: inventory(rows, cfg.External), External: cfg.External,
		Addons: []string{}, Jobs: []string{}, Blockers: []string{},
		Unknowns: []string{"cluster access and permissions", "image availability", "assigned local ports"},
	}
	if err = plan.target(&w, target); err != nil {
		return LaunchPlan{}, err
	}
	if cfg.Addons[config.MongoDB].Preset {
		plan.Permissions = append(plan.Permissions, "retain MongoDB data and credentials")
		if w.Backend == cluster.Existing {
			plan.Blockers = append(plan.Blockers, "the MongoDB preset requires a Bothy-managed local cluster")
		}
	}
	plan.resources(&w, cfg)
	return plan, nil
}

func (p *LaunchPlan) target(w *Workspace, target cluster.Options) error {
	if target.Attempt != "" {
		p.Attempt = target.Attempt
		p.NamespaceUID = w.State.Attempt.NamespaceUID
		if w.State.Namespace != "" {
			p.Blockers = append(p.Blockers, "runner workspace already used, choose a fresh --attempt ID")
		}
		p.Unknowns = append(p.Unknowns, "new namespace UID and runner claim")
	} else if w.State.Attempt.ID != "" {
		p.Blockers = append(p.Blockers, "select this runner workspace with --attempt ID")
	}

	// SelectRuntime normally probes Apple Container on a Mac without a saved target.
	automatic := target.Runtime == "" && target.Context == "" && w.State.Runtime == ""
	if automatic {
		target.Runtime = kindBackend
	}
	if err := w.SelectRuntime(target); err != nil {
		return err
	}
	if automatic && runtime.GOOS == macOS {
		w.Provider, w.Backend = autoRuntime, autoRuntime
		p.Unknowns = append(p.Unknowns, "automatic runtime and tools (Apple Container or Kind with Docker)")
	}
	p.Runtime, p.Cluster = w.Provider, w.Cluster
	if strings.Contains(p.Cluster, "://") {
		p.Cluster = "[redacted]"
	}
	p.SavedTarget = w.State.Runtime != "" && w.Provider == w.State.Runtime && w.Cluster == w.State.Cluster &&
		(w.Backend != cluster.Existing || w.Kubeconfig == w.State.Kubeconfig)
	if w.State.needsCleanup() && !p.SavedTarget {
		p.Blockers = append(p.Blockers, "run bothy down before changing cluster or runtime")
	}
	if w.Backend == cluster.Existing {
		p.Permissions = append(p.Permissions, "use existing Kubernetes context")
	} else {
		p.Actions = append(p.Actions, "create or reuse managed cluster")
		p.Permissions = append(p.Permissions, "manage local cluster")
	}
	if p.Attempt != "" {
		p.Actions = append(p.Actions, "create a new namespace for this attempt")
	} else {
		p.Actions = append(p.Actions, "create or verify workspace namespace")
	}
	p.Permissions = append(p.Permissions, "manage workspace resources", "pull images")
	return nil
}

func (p *LaunchPlan) resources(w *Workspace, cfg config.Config) {
	enabled, extra := stack.SelectedAddons(cfg)
	for _, name := range config.Builtins() {
		if enabled[name] {
			p.Addons = append(p.Addons, name)
		}
	}
	p.Addons = append(p.Addons, extra...)
	w.Plan = stack.Plan{Addons: p.Addons, Functions: map[string]config.Function{}}
	if len(p.Addons) > 0 {
		p.Actions = append(p.Actions, "provision add-ons")
	}
	if enabled["secrets"] || len(cfg.AWS.Secrets) > 0 {
		p.Permissions = append(p.Permissions, "read secret files")
	}
	if enabled["inotify"] || enabled["sealed-secrets"] || enabled[config.Ministack] && enabled[config.LGTM] {
		p.Permissions = append(p.Permissions, "change cluster-wide settings")
		if w.Backend == cluster.Existing {
			p.Blockers = append(p.Blockers, "selected add-ons require a managed cluster")
		}
	}
	for _, name := range cfg.JobOrder {
		job := cfg.Jobs[name]
		if *job.Deploy {
			p.Jobs = append(p.Jobs, name)
			p.Actions = append(p.Actions, "run job "+name)
			p.Permissions = append(p.Permissions, "run prerequisite jobs")
			if *job.Build || job.Image == "" {
				p.Blockers = append(p.Blockers, name+" needs a published job image")
			}
		}
	}
	p.existingConnections(cfg)
	p.projects(w, cfg)
}

func (p *LaunchPlan) existingConnections(cfg config.Config) {
	if cfg.Imported != nil {
		p.Unknowns = append(p.Unknowns, "cloud permissions and data are outside the infrastructure export")
	}

	for _, name := range append(slices.Sorted(maps.Keys(cfg.Projects)), cfg.JobOrder...) {
		project := cfg.Projects[name]
		if project == nil {
			project = cfg.Jobs[name]
		}
		if !*project.Deploy {
			continue
		}
		for _, alias := range project.Connect {
			ref := cfg.Connections[alias]
			if ep := ref.Endpoint; ep != nil {
				p.Endpoints = append(p.Endpoints, name+" "+ep.Variable+" via "+alias)
				p.Unknowns = append(p.Unknowns, "access to "+alias+" from "+name)
			}
			for _, key := range ref.Keys {
				p.SecretRefs = append(p.SecretRefs, ref.Secret+"/"+key)
			}
		}
	}
	if len(p.SecretRefs) > 0 {
		slices.Sort(p.SecretRefs)
		p.SecretRefs = slices.Compact(p.SecretRefs)
		p.Permissions = append(p.Permissions, "use existing Kubernetes Secret references")
		p.Unknowns = append(p.Unknowns, "Secret and key availability in the workspace namespace")
	}
}

func (p *LaunchPlan) projects(w *Workspace, cfg config.Config) {
	helm := len(w.State.Releases) > 0
	active := []string{}
	for _, row := range p.Services {
		if row.Owner != config.OwnerBothy || !row.Enabled {
			continue
		}
		active = append(active, row.Name)
		project := cfg.Projects[row.Name]
		if *project.Build {
			w.Plan.Build = append(w.Plan.Build, row.Name)
			p.build(row.Name, project)
		} else if project.Image == "" && project.Helm == nil {
			p.Blockers = append(p.Blockers, row.Name+" needs a published image")
		}
		switch {
		case project.Helm != nil:
			helm = true
			p.chart(row.Name, project.Helm)
		case project.Overlay != "":
			p.Actions = append(p.Actions, "apply Kustomize overlay for "+row.Name)
			p.Unknowns = append(p.Unknowns, "overlay resources for "+row.Name)
		default:
			p.Actions = append(p.Actions, "deploy "+row.Name)
		}
		if patch := project.DevPatch; patch != nil {
			p.Actions = append(p.Actions, "patch environment for "+patch.Deployment+"/"+patch.Container)
		}
		if f := project.Lambda; f != nil && !*project.Build && f.Artifact != nil {
			w.Plan.Functions[row.Name] = *f
			p.Permissions = append(p.Permissions, "stage function artifacts")
		}
	}
	if len(active) == 0 {
		p.Blockers = append(p.Blockers, "enable at least one project")
	}
	p.reconcile(w.State, cfg, active)
	p.transport(w, cfg, active)
	tools := w.requiredTools()
	if helm {
		tools = append(tools, "helm")
	}
	slices.Sort(tools)
	p.MissingTools = missingTools(slices.Compact(tools))
	slices.Sort(p.Permissions)
	p.Permissions = slices.Compact(p.Permissions)
}

func (p *LaunchPlan) build(name string, project *config.Project) {
	p.Actions = append(p.Actions, "build "+name)
	p.Permissions = append(p.Permissions, "build project code")
	if project.Custom != nil {
		p.Permissions = append(p.Permissions, "execute custom build commands")
	}
	if len(project.BuildSecrets) > 0 {
		p.Permissions = append(p.Permissions, "use build secrets")
	}
	if info, err := os.Stat(project.Context); err != nil || !info.IsDir() {
		p.Blockers = append(p.Blockers, name+" needs a local build context")
	}
}

func (p *LaunchPlan) chart(name string, chart *config.Helm) {
	if chart.Version != "" {
		p.Actions = append(p.Actions, "download chart for "+name+" at "+chart.Version)
		p.Permissions = append(p.Permissions, "download Helm charts")
	}
	p.Actions = append(p.Actions, "install or upgrade Helm release "+chart.Release)
	p.Permissions = append(p.Permissions, "run Helm hooks")
	p.Unknowns = append(p.Unknowns, "chart resources and hooks for "+name)
}

func (p *LaunchPlan) reconcile(state State, cfg config.Config, active []string) {
	wanted := map[string]bool{}
	for _, name := range active {
		if chart := cfg.Projects[name].Helm; chart != nil {
			wanted[chart.Release] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(state.Releases)) {
		release := state.Releases[name]
		if !wanted[release.Name] {
			p.Actions = append(p.Actions, "uninstall saved Helm release "+release.Name)
			p.Permissions = append(p.Permissions, "remove chart-managed resources and data")
		}
	}
	for _, name := range slices.Concat(state.Selected, state.Addons) {
		if _, chart := state.Releases[name]; chart {
			continue
		}
		current := cfg.Projects[name]
		if !slices.Contains(p.Addons, name) && (!slices.Contains(active, name) || current.Helm != nil) {
			p.Actions = append(p.Actions, "remove deselected workload "+name)
			p.Permissions = append(p.Permissions, "remove workspace workloads")
		}
	}
}

func (p *LaunchPlan) transport(w *Workspace, cfg config.Config, active []string) {
	if len(w.Plan.Build) > 0 && w.Backend == cluster.Existing {
		switch {
		case w.Registry != "":
			p.Actions = append(p.Actions, "push builds to "+w.Registry)
			p.Permissions = append(p.Permissions, "push registry images")
		case w.ImageMode == "":
			p.Blockers = append(p.Blockers, "local builds on this context need --registry or published images")
		}
	}
	ports := map[string][]config.Port{}
	for _, name := range active {
		ports[name] = cfg.Projects[name].Ports
	}
	services := config.Services()
	for _, name := range p.Addons {
		ports[name] = cfg.Addons[name].Ports
		if ports[name] == nil {
			ports[name] = services[name].Ports
		}
	}
	for _, name := range slices.Sorted(maps.Keys(ports)) {
		if slices.ContainsFunc(ports[name], func(v config.Port) bool { return v.Local > 0 }) {
			p.Actions = append(p.Actions, "forward "+name+" on loopback")
			p.Permissions = append(p.Permissions, "open local listeners")
		}
	}
}
