package stack

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/deploy/images"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/project/config"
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
	if err := r.projectPorts(name, ports, job); err != nil {
		return err
	}
	persistent := false
	if extra && c.Addons[name].Preset {
		r.plan.Presets = append(r.plan.Presets, name)
		p.Ports = ports
		service := r.services[name]
		service.Configure(name, p)
		persistent = service.DataDir != ""
	}
	stage := filepath.Join(r.Out, group, name)
	k := r.overlay(name)
	image, err := r.projectImage(name, stage, p, built)
	if err != nil {
		return err
	}
	if len(image) > 0 {
		k["images"] = []map[string]string{image}
	}
	if p.Helm != nil {
		return r.addRelease(name, p, image, firstForward)
	}
	resource, err := r.resource(name, stage, p, job, persistent, k)
	if err != nil {
		return err
	}
	k["resources"] = []string{resource}
	if p.Lambda != nil {
		r.addFunction(name, *p.Lambda, built, k)
	}
	if err := manifest.Write(filepath.Join(stage, "kustomization.yaml"), k); err != nil {
		return err
	}

	if job {
		return r.jobStage(name, group, stage)
	}
	return nil
}

func (r *renderer) projectPorts(name string, ports []config.Port, job bool) error {
	for i := range ports {
		v := &ports[i]
		if v.Port < 1 || v.Port > 65535 || !slices.Contains([]string{"", config.TCP, "SCTP", "UDP"}, v.Protocol) {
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

	return nil
}

func (r *renderer) addBuild(name string, p *config.Project) error {
	if r.Backend == cluster.Existing {
		if _, err := existingBuildFlags(r.Target); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	r.plan.Build = append(r.plan.Build, name)
	a, err := r.artifact(name, p)
	if err != nil {
		return err
	}
	switch {
	case r.live && r.Backend == cluster.Existing && r.ImageMode == cluster.ImageMinikube:
		a["hooks"] = object{afterHook: []object{{commandField: []string{r.Binary, hookCommand, "load-minikube", name}}}}
	case p.Helm != nil && r.live && r.Native:
		a["hooks"] = object{afterHook: []object{{commandField: []string{r.Binary, hookCommand, "load-helm", name}}}}
	default:
		r.loadManifests = true
	}
	r.artifacts = append(r.artifacts, a)
	return nil
}

func publishedImage(name string, p *config.Project) (map[string]string, error) {
	if p.Image == "" || strings.ContainsAny(p.Image, " \t\r\n") {
		return nil, fmt.Errorf("%s: specify a published image", name)
	}
	repo, digest, _ := strings.Cut(p.Image, "@")
	tag := p.Tag
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		if tag == "" {
			tag = repo[i+1:]
		}
		repo = repo[:i]
	}
	image := map[string]string{nameField: name, "newName": repo}
	if digest != "" {
		if p.Tag != "" {
			return nil, fmt.Errorf("%s: choose a tag or digest", name)
		}
		image["digest"] = digest
	} else {
		if tag == "" {
			tag = "latest"
		}
		image["newTag"] = tag
	}

	return image, nil
}

func (r *renderer) addRelease(name string, p *config.Project, image map[string]string, firstForward int) error {
	if patch := p.DevPatch; patch != nil {
		r.plan.HelmPatch = &manifest.Environment{
			Deployment: patch.Deployment,
			Container:  patch.Container,
			Variables:  projectEnvironment(p),
		}
	}
	if r.plan.HelmPatch != nil && len(r.releases) > 0 {
		return errors.New("development patches for Helm require exactly one enabled chart")
	}
	release, target, err := helm.Chart(r.Target, name, p, image, r.plan.HelmPatch)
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

func (r *renderer) resource(name, stage string, p *config.Project, job, persistent bool, k object) (string, error) {
	if p.Overlay == "" {
		docs, err := r.workload(name, p, job, persistent)
		if err != nil {
			return "", err
		}
		const file = "workload.yaml"
		return file, manifest.Write(filepath.Join(stage, file), docs...)
	}
	source := config.ResolvePath(r.Root, p.Overlay)
	if _, err := os.Stat(filepath.Join(source, "kustomization.yaml")); err != nil {
		return "", err
	}

	if p.DevPatch != nil {
		patches, err := r.developmentPatch(p)
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		k["patches"] = patches
	}
	// Kustomize resolves bases from the physical overlay path, including on macOS under /var.
	if err := os.MkdirAll(stage, 0700); err != nil {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(stage)
	if err != nil {
		return "", err
	}
	return filepath.Rel(dir, source)
}

func (r *renderer) jobStage(name, group, stage string) error {
	path, err := filepath.Rel(r.Root, stage)
	if err != nil {
		return err
	}
	remove := r.Kube("delete", "job", name, "--ignore-not-found")
	if r.Owner != "" {
		remove = r.Kube(
			"delete",
			"job",
			"--ignore-not-found",
			"-l",
			r.Selector(),
			"--field-selector",
			"metadata.name="+name,
		)
	}
	hooks := object{
		"before":  hook(remove.Args...),
		afterHook: hook(r.Kube("wait", "--for=condition=complete", "job/"+name, "--timeout=300s").Args...),
	}
	r.modules = append(
		r.modules,
		object{
			apiVersionField: r.app[apiVersionField],
			kindField:       "Config",
			metadataField:   object{nameField: group},
			"manifests":     object{"kustomize": object{pathsField: []string{path}}},
			"deploy": object{
				"kubeContext": r.Context,
				"kubectl":     object{"defaultNamespace": r.Namespace, "hooks": hooks},
			},
		},
	)
	r.plan.Stages = append(r.plan.Stages, group)
	return nil
}

func (r *renderer) projectImage(name, stage string, p *config.Project, built bool) (map[string]string, error) {
	if built {
		return nil, r.addBuild(name, p)
	}
	if p.Helm != nil && p.Image == "" {
		return map[string]string{}, nil
	}
	image, err := publishedImage(name, p)
	if err != nil {
		return nil, err
	}
	if p.Platform != "" {
		if r.Backend == cluster.Existing {
			return nil, fmt.Errorf(
				"%s: omit platform on an existing cluster so Kubernetes can select the published image",
				name,
			)
		}
		r.plan.Preload = append(r.plan.Preload, images.Preload{Platform: p.Platform, Dir: stage, Image: image})
	}
	return image, nil
}

func (r *renderer) addFunction(name string, f config.Function, built bool, k object) {
	if built {
		f.Artifact = nil
	}
	r.plan.Functions[name] = f
	if f.Artifact != nil {
		k["configMapGenerator"] = []object{{nameField: name + "-artifact", "literals": []string{"version=unresolved"}}}
	}
}
