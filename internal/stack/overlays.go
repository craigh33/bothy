package stack

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/craigh33/bothy/deployments"
	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/manifest"
)

func (r *renderer) addons(c config.Config) error {
	builtins := config.Builtins()
	if err := r.selectAddons(c.AWS, builtins); err != nil {
		return err
	}
	for _, name := range builtins {
		service, ok := r.services[name]
		if !ok {
			continue
		}
		a := c.Addons[name]
		if err := r.writeAddon(name, a); err != nil {
			return err
		}
		if !r.enabled[name] {
			continue
		}
		if a.Ports == nil {
			a.Ports = service.Ports
		}
		for _, p := range a.Ports {
			if err := r.forward(name, &p); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *renderer) writeAddon(name string, a config.Addon) error {
	source := filepath.Join(r.Root, deployments.LocalOverlay, name)
	if a.Overlay != "" {
		source = config.ResolvePath(r.Root, a.Overlay)
	}
	dir := filepath.Join(r.Out, "addons", name)
	path, err := filepath.Rel(dir, source)
	if err != nil {
		return err
	}
	resources := []string{path}
	if name == config.LGTM && r.enabled[config.Ministack] {
		vector, err := filepath.Rel(dir, filepath.Join(r.Root, deployments.LocalOverlay, "vector"))
		if err != nil {
			return err
		}
		resources = append(resources, vector)
		if r.Owner != "" {
			a.Patches = append(
				a.Patches,
				object{
					"target": object{kindField: "ClusterRoleBinding", nameField: "bothy-vector"},
					"patch":  "- op: replace\n  path: /metadata/name\n  value: bothy-vector-" + r.Owner,
				},
			)
		}
	}
	k := r.overlay("")
	k["resources"] = resources
	if a.Images != nil {
		k["images"] = a.Images
	}
	if a.Patches != nil {
		k["patches"] = a.Patches
	}

	if err := manifest.Write(filepath.Join(dir, "kustomization.yaml"), k); err != nil {
		return err
	}
	if name != config.Postgres {
		return nil
	}

	// Pre-19 workspaces retain their data volume across bothy down.
	if a.Overlay == "" && len(a.Images) == 0 {
		k["images"] = []object{{nameField: config.Postgres, "newTag": "16-alpine"}}
	}
	return manifest.Write(filepath.Join(r.Out, "addons", postgres16Overlay, "kustomization.yaml"), k)
}

func (r *renderer) selectAddons(aws config.AWSConfig, builtins []string) error {
	if aws.Configured() {
		r.enabled["aws-services"] = true
	}
	if r.enabled["aws-services"] {
		r.enabled[config.Ministack] = true
	}
	for _, name := range builtins {
		if r.enabled[name] {
			if _, chart := r.plan.Releases[name]; chart || slices.Contains(r.apps, "apps/"+name) {
				return fmt.Errorf("project conflicts with add-on %s", name)
			}
			r.plan.Addons = append(r.plan.Addons, name)
		}
	}

	return nil
}
