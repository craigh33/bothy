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
	if c.AWS.Configured() {
		r.enabled["aws-services"] = true
	}
	if r.enabled["aws-services"] {
		r.enabled["ministack"] = true
	}
	for _, name := range config.Builtins {
		if r.enabled[name] {
			if _, chart := r.plan.Releases[name]; chart || slices.Contains(r.apps, "apps/"+name) {
				return fmt.Errorf("project conflicts with add-on %s", name)
			}
			r.plan.Addons = append(r.plan.Addons, name)
		}
	}
	for _, name := range config.Builtins {
		service, ok := config.Services[name]
		if !ok {
			continue
		}
		a := c.Addons[name]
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
		if name == "lgtm" && r.enabled["ministack"] {
			vector, err := filepath.Rel(dir, filepath.Join(r.Root, deployments.LocalOverlay, "vector"))
			if err != nil {
				return err
			}
			resources = append(resources, vector)
			if r.Owner != "" {
				a.Patches = append(
					a.Patches,
					object{
						"target": object{"kind": "ClusterRoleBinding", "name": "bothy-vector"},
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
		if err = manifest.Write(filepath.Join(dir, "kustomization.yaml"), k); err != nil {
			return err
		}
		if r.enabled[name] {
			if a.Ports == nil {
				a.Ports = service.Ports
			}
			for _, p := range a.Ports {
				if err = r.forward(name, &p); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
