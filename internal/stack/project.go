package stack

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/helm"
	"github.com/craigh33/bothy/internal/images"
	"github.com/craigh33/bothy/internal/manifest"
)

func (r *renderer) project(name string, c config.Config) error {
	p, job := c.Jobs[name]
	group := "apps"
	if !job {
		p = c.Projects[name]
	} else {
		group = "job-" + name
	}
	extra := p == nil
	if extra {
		a := c.Addons[name]
		group = "addons"
		p = &config.Project{Image: a.Image, Ports: a.Ports, Container: a.Container, Pod: a.Pod, Env: a.Env}
	} else if !*p.Deploy {
		return nil
	}
	built := !extra && *p.Build
	if job && built {
		return fmt.Errorf("%s: jobs require a published image", name)
	}
	if !job && !extra && p.Helm == nil {
		r.apps = append(r.apps, "apps/"+name)
	}
	firstForward := len(r.forwards)
	ports := slices.Clone(p.Ports)
	for i := range ports {
		v := &ports[i]
		if v.Port < 1 || v.Port > 65535 || !slices.Contains([]string{"", "TCP", "SCTP", "UDP"}, v.Protocol) {
			return fmt.Errorf("%s: invalid port or protocol", name)
		}
		if v.Local != 0 {
			if job {
				return fmt.Errorf("%s: cannot forward a job", name)
			}
			if err := r.forward(name, v); err != nil {
				return err
			}
		}
	}
	if extra && c.Addons[name].Preset {
		r.plan.Presets = append(r.plan.Presets, name)
		p.Ports = ports
		config.Services[name].Configure(name, p)
	}
	stage := filepath.Join(r.Out, group, name)
	k := r.overlay(name)
	var image map[string]string
	if built {
		r.plan.Build = append(r.plan.Build, name)
		a, err := r.artifact(name, p)
		if err != nil {
			return err
		}
		if p.Helm != nil && r.live && r.Native {
			a["hooks"] = object{"after": []object{{"command": []string{r.Binary, "_hook", "load-helm", name}}}}
		} else {
			r.loadManifests = true
		}
		r.artifacts = append(r.artifacts, a)
	} else if p.Helm == nil || p.Image != "" {
		if p.Image == "" || strings.ContainsAny(p.Image, " \t\r\n") {
			return fmt.Errorf("%s: specify a published image", name)
		}
		repo, digest, _ := strings.Cut(p.Image, "@")
		tag := p.Tag
		if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
			if tag == "" {
				tag = repo[i+1:]
			}
			repo = repo[:i]
		}
		image = map[string]string{"name": name, "newName": repo}
		if digest != "" {
			if p.Tag != "" {
				return fmt.Errorf("%s: choose a tag or digest", name)
			}
			image["digest"] = digest
		} else {
			if tag == "" {
				tag = "latest"
			}
			image["newTag"] = tag
		}
		k["images"] = []map[string]string{image}
		if p.Platform != "" {
			r.plan.Preload = append(r.plan.Preload, images.Preload{Platform: p.Platform, Dir: stage, Image: image})
		}
	}

	if p.Helm != nil {
		release, target, err := helm.Chart(r.Target, name, p, image)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		for project, other := range r.plan.Releases {
			if other.Name == target.Name || other.Deployment == target.Deployment ||
				target.Service != "" && other.Service == target.Service {
				return fmt.Errorf("%s and %s share a Helm release, Deployment or Service", project, name)
			}
		}
		for _, f := range r.forwards[firstForward:] {
			f["resourceName"] = target.Service
		}
		r.plan.Releases[name] = target
		r.releases = append(r.releases, release)
		return nil
	}
	if p.Overlay != "" {
		source := config.ResolvePath(r.Root, p.Overlay)
		if _, err := os.Stat(filepath.Join(source, "kustomization.yaml")); err != nil {
			return err
		}
		path, err := filepath.Rel(stage, source)
		if err != nil {
			return err
		}
		k["resources"] = []string{path}
	} else {
		docs, err := workload(name, p, job, built)
		if err != nil {
			return err
		}
		if extra && c.Addons[name].Preset && config.Services[name].DataDir != "" {
			docs[0]["spec"].(object)["strategy"] = object{"type": "Recreate"}
			docs = append(
				docs,
				object{
					"apiVersion": "v1",
					"kind":       "PersistentVolumeClaim",
					"metadata":   object{"name": name + "-data"},
					"spec": object{
						"accessModes":      []string{"ReadWriteOnce"},
						"storageClassName": "standard",
						"resources":        object{"requests": object{"storage": "5Gi"}},
					},
				},
			)
		}
		if err := manifest.Write(filepath.Join(stage, "workload.yaml"), docs...); err != nil {
			return err
		}
		k["resources"] = []string{"workload.yaml"}
	}
	if p.Lambda != nil {
		r.enabled["aws-services"] = true
		f := *p.Lambda
		if built {
			f.Artifact = nil
		}
		r.plan.Functions[name] = f
		if f.Artifact != nil {
			k["configMapGenerator"] = []object{{"name": name + "-artifact", "literals": []string{"version=unresolved"}}}
		}
	}
	if err := manifest.Write(filepath.Join(stage, "kustomization.yaml"), k); err != nil {
		return err
	}
	if job {
		path, err := filepath.Rel(r.Root, stage)
		if err != nil {
			return err
		}
		hooks := object{
			"before": hook(r.Kube("delete", "job", name, "--ignore-not-found").Args...),
			"after":  hook(r.Kube("wait", "--for=condition=complete", "job/"+name, "--timeout=300s").Args...),
		}
		r.modules = append(
			r.modules,
			object{
				"apiVersion": r.app["apiVersion"],
				"kind":       "Config",
				"metadata":   object{"name": group},
				"manifests":  object{"kustomize": object{"paths": []string{path}}},
				"deploy": object{
					"kubeContext": r.Context,
					"kubectl":     object{"defaultNamespace": r.Namespace, "hooks": hooks},
				},
			},
		)
		r.plan.Stages = append(r.plan.Stages, group)
	}
	return nil
}
