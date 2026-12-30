package stack

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/cloud/ministack"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/deploy/images"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

// A renderer collects the resources for a single configuration. Only a successful
// render replaces the plan used by the stack.
type renderer struct {
	*cluster.Target

	services map[string]config.Service
	plan     Plan
	live     bool
	allocate func(string, int, int) (int, error)
	used     map[int]bool
	enabled  map[string]bool

	app                                    object
	apps                                   []string
	modules, artifacts, releases, forwards []object
	loadManifests                          bool
}

// Configure renders the selected workloads and saves the plan for subsequent hooks.
func (s *Stack) Configure(c config.Config, live bool, allocate func(string, int, int) (int, error)) error {
	r := renderer{
		Target:   &s.Target,
		services: config.Services(),
		live:     live,
		allocate: allocate,
		used:     map[int]bool{},
		forwards: []object{},
		plan: Plan{
			Releases:  map[string]helm.Release{},
			Flags:     c.Flags,
			Secrets:   c.Secrets,
			Resources: c.LocalResources(),
			AWS:       c.AWS,
			Databases: c.Databases,
			Functions: map[string]config.Function{},
			Stages:    []string{},
			Build:     []string{},
			Addons:    []string{},
			Preload:   []images.Preload{},
		},
	}
	r.enabled, r.plan.Extensions = SelectedAddons(c)
	data, err := os.ReadFile(filepath.Join(s.Root, "deployments/skaffold.yaml"))
	if err != nil {
		return err
	}
	if err = yaml.Unmarshal(data, &r.app); err != nil {
		return err
	}
	for _, name := range slices.Concat(slices.Sorted(maps.Keys(c.Projects)), c.JobOrder, r.plan.Extensions) {
		if err := r.project(name, c); err != nil {
			return err
		}
	}
	if len(r.apps) == 0 && len(r.releases) == 0 {
		return errors.New("enable at least one project")
	}
	if err := r.addons(c); err != nil {
		return err
	}
	if err := r.write(); err != nil {
		return err
	}
	s.Plan = r.plan
	return nil
}

func (r *renderer) overlay(name string) object {
	k := object{
		apiVersionField: "kustomize.config.k8s.io/v1beta1",
		kindField:       "Kustomization",
		namespaceField:  r.Namespace,
	}
	if r.Owner != "" {
		pairs := r.OwnershipLabels()
		if name != "" {
			pairs["bothy.dev/project"] = name
		}
		k["labels"] = []object{{"pairs": pairs}}
	}
	return k
}

func (r *renderer) forward(name string, p *config.Port) error {
	if p.Port < 1 || p.Port > 65535 || p.Local < 1 || p.Local > 65535 || p.Protocol != "" && p.Protocol != config.TCP {
		return fmt.Errorf("%s: forwarding requires a valid TCP port and localPort", name)
	}
	if r.allocate != nil {
		n, err := r.allocate(name, p.Port, p.Local)
		if err != nil {
			return err
		}
		p.Local = n
	}
	if r.used[p.Local] {
		return fmt.Errorf("%s: duplicate localPort %d", name, p.Local)
	}
	r.used[p.Local] = true
	r.forwards = append(
		r.forwards,
		object{
			"resourceType": "service",
			"resourceName": name,
			namespaceField: r.Namespace,
			"port":         p.Port,
			"localPort":    p.Local,
		},
	)
	return nil
}

func hook(args ...string) []object { return []object{{"host": object{commandField: args}}} }

func (r *renderer) write() error {
	k := r.overlay("")
	k["resources"] = r.apps
	if err := manifest.Write(filepath.Join(r.Out, "kustomization.yaml"), k); err != nil {
		return err
	}
	path, err := filepath.Rel(r.Root, r.Out)
	if err != nil {
		return err
	}
	manifests := object{"kustomize": object{pathsField: []string{path}}}
	if err := r.configureBuild(); err != nil {
		return err
	}
	if r.live && r.Backend == "apple" && r.loadManifests {
		manifests["hooks"] = object{afterHook: hook(r.Binary, hookCommand, "load")}
	}
	kubectl := object{"defaultNamespace": r.Namespace}
	if _, err = os.Stat(
		ministack.StatePath(r.Target),
	); len(r.plan.Functions) > 0 ||
		err == nil && r.enabled[config.Ministack] {
		kubectl["hooks"] = object{afterHook: hook(r.Binary, hookCommand, "lambdas")}
	}
	deploy := object{"kubeContext": r.Context}
	if len(r.apps) > 0 {
		deploy["kubectl"] = kubectl
		r.app["manifests"] = manifests
	} else {
		delete(r.app, "manifests")
	}
	if len(r.releases) > 0 {
		flags := []string{"--labels", r.Selector(), "--hide-notes", "--skip-crds"}
		if r.plan.HelmPatch != nil && r.live {
			path, err := helm.PreparePatch(r.Target, *r.plan.HelmPatch)
			if err != nil {
				return err
			}
			flags = append(flags, "--post-renderer", path)
		}
		deploy["helm"] = object{"releases": r.releases, "flags": object{"install": flags, "upgrade": flags}}
	}
	r.app["deploy"] = deploy
	r.app["portForward"] = r.forwards
	if err := manifest.Write(filepath.Join(r.Out, "skaffold.yaml"), append(r.modules, r.app)...); err != nil {
		return err
	}
	return store.Save(filepath.Join(r.Out, "selection.json"), r.plan)
}

func (r *renderer) configureBuild() error {
	if len(r.artifacts) == 0 {
		delete(r.app, "build")
		return nil
	}
	build, ok := r.app["build"].(object)
	if !ok {
		return errors.New("missing Skaffold build settings")
	}
	build["artifacts"] = r.artifacts
	if r.Native {
		build["local"] = object{"push": true}
		build["insecureRegistries"] = []string{r.Registry}
	} else if r.Backend == cluster.Existing {
		local, ok := build["local"].(object)
		if !ok {
			return errors.New("missing Skaffold local build settings")
		}
		local["push"] = r.ImageMode == cluster.ImageRegistry
	}
	return nil
}

// SelectedAddons returns the built-in steps and extensions needed by a resolved configuration.
func SelectedAddons(c config.Config) (map[string]bool, []string) {
	enabled := map[string]bool{}
	var extensions []string
	builtins := config.Builtins()
	for name := range c.Addons {
		if slices.Contains(builtins, name) {
			enabled[name] = true
		} else {
			extensions = append(extensions, name)
		}
	}
	slices.Sort(extensions)
	if len(c.Flags) > 0 {
		enabled[config.Unleash] = true
	}
	if len(c.Secrets) > 0 {
		enabled["secrets"] = true
	}
	if enabled["secrets"] {
		enabled["sealed-secrets"] = true
	}
	if len(c.Databases) > 0 {
		enabled["databases"] = true
	}
	if enabled["databases"] || enabled[config.Unleash] {
		enabled[config.Postgres] = true
	}
	for _, projects := range []map[string]*config.Project{c.Projects, c.Jobs} {
		for _, p := range projects {
			if p.Lambda != nil && p.Deploy != nil && *p.Deploy {
				enabled["aws-services"] = true
			}
		}
	}
	if c.AWS.Configured() {
		enabled["aws-services"] = true
	}
	if enabled["aws-services"] {
		enabled[config.Ministack] = true
	}
	return enabled, extensions
}
