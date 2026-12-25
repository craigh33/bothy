// Package helm resolves chart packages and manages workspace-owned releases.
package helm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/config"
)

type object = map[string]any

// Release tracks resource names independently of subsequent chart or config changes.
type Release struct {
	Name       string `json:"name"`
	Deployment string `json:"deployment,omitempty"`
	Service    string `json:"service,omitempty"`
}

// Chart preflights the chart and returns its Skaffold settings and resource names.
func Chart(
	s *cluster.Target,
	name string,
	p *config.Project,
	image map[string]string,
) (map[string]any, Release, error) {
	h := p.Helm
	target := Release{Name: h.Release, Deployment: h.Deployment, Service: h.Service}
	if _, err := exec.LookPath("helm"); err != nil {
		return nil, target, errors.New("install Helm to use helm.chart")
	}
	for _, v := range h.Values {
		if info, err := os.Stat(v); err != nil || !info.Mode().IsRegular() {
			return nil, target, fmt.Errorf("missing helm.values file %s", v)
		}
	}
	ctx := context.Background()
	chart := h.Chart
	if h.Version != "" {
		// Fetch once so preflight, Skaffold and development upgrades use the same archive.
		var err error
		chart, err = pullChart(ctx, filepath.Join(s.Out, "charts", name), h)
		if err != nil {
			return nil, target, err
		}
	} else if info, err := os.Stat(filepath.Join(chart, "Chart.yaml")); err != nil || !info.Mode().IsRegular() {
		return nil, target, fmt.Errorf("expected Chart.yaml in helm.chart %s", chart)
	}
	ref := projectImage(name, *p.Build, image)
	release, args, err := releaseSettings(h, chart, s.Namespace, ref)
	if err != nil {
		return nil, target, err
	}
	// Check the actual rendered resources before changing a running workspace.
	rendered, err := command.Output(exec.CommandContext(ctx, "helm", args...))
	if err != nil {
		return nil, target, err
	}
	var resources chartResources
	if err = resources.read(rendered, s.Namespace); err != nil {
		return nil, target, err
	}
	if err = resources.selectNames(name, &target, len(p.Ports) > 0); err != nil {
		return nil, target, err
	}
	if err = resources.check(target, p.Ports, ref); err != nil {
		return nil, target, err
	}
	return release, target, nil
}

func pullChart(ctx context.Context, dir string, h *config.Helm) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	pull := []string{"pull", h.Chart, "--version", h.Version}
	if h.Repo != "" {
		pull = append(pull, "--repo", h.Repo)
	}
	cmd := exec.CommandContext(ctx, "helm", pull...)
	cmd.Dir = dir
	if _, err := command.Output(cmd); err != nil {
		return "", fmt.Errorf("pull %s version %s: %w", h.Chart, h.Version, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	if len(files) != 1 || !files[0].Type().IsRegular() || !strings.HasSuffix(files[0].Name(), ".tgz") {
		return "", errors.New("expected one Helm chart archive")
	}

	chart := filepath.Join(dir, files[0].Name())
	return chart, checkArchive(ctx, chart, h)
}

func checkArchive(ctx context.Context, chart string, h *config.Helm) error {
	metadata, err := command.Output(exec.CommandContext(ctx, "helm", "show", "chart", chart))
	if err != nil {
		return err
	}
	var packaged struct{ Name, Version string }
	if err := yaml.Unmarshal([]byte(metadata), &packaged); err != nil {
		return err
	}
	if packaged.Version != h.Version {
		return fmt.Errorf(
			"downloaded chart version %q does not match helm.version %q",
			packaged.Version,
			h.Version,
		)
	}
	if !strings.HasPrefix(h.Chart, "https://") && packaged.Name != filepath.Base(h.Chart) {
		return fmt.Errorf("downloaded chart %q does not match helm.chart %q", packaged.Name, h.Chart)
	}
	return nil
}

type imageReference struct {
	repo, tag, ref string
}

func projectImage(name string, build bool, image map[string]string) imageReference {
	repo, tag := image["newName"], image["newTag"]
	if build {
		// Skaffold's Helm post-renderer replaces this artifact with its built reference.
		repo, tag = name, "dev"
	}
	ref := repo + ":" + tag
	if digest := image["digest"]; digest != "" {
		ref = repo + "@" + digest
		tag = "latest@" + digest
	}

	return imageReference{repo: repo, tag: tag, ref: ref}
}

func releaseSettings(h *config.Helm, chart, namespace string, image imageReference) (object, []string, error) {
	args := []string{"template", h.Release, chart, "--namespace", namespace, "--skip-tests"}
	for _, v := range h.Values {
		args = append(args, "--values", v)
	}
	release := object{
		"name":                  h.Release,
		"namespace":             namespace,
		"chartPath":             chart,
		"skipTests":             true,
		"skipBuildDependencies": true,
		"wait":                  true,
	}
	if len(h.Values) > 0 {
		release["valuesFiles"] = h.Values
	}

	if image.repo != "" {
		set := map[string]string{h.RepositoryKey: image.repo, h.TagKey: image.tag}
		if h.ImageKey != "" {
			set = map[string]string{h.ImageKey: image.ref}
		}
		release["setValues"] = set
		for k, v := range set {
			if strings.ContainsAny(v, ",\\{}") {
				return nil, nil, errors.New("invalid Helm image reference")
			}
			args = append(args, "--set-string", k+"="+v)
		}
	}

	return release, args, nil
}

type chartResources struct {
	deployments, services []string
	ports                 map[string][]int
	images                map[string][]string
}

func (r *chartResources) read(rendered, namespace string) error {
	dec := yaml.NewDecoder(strings.NewReader(rendered))
	r.ports = map[string][]int{}
	r.images = map[string][]string{}
	for {
		var doc chartResource
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}

		if err := r.add(&doc, namespace); err != nil {
			return err
		}
	}
	return nil
}

type chartResource struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name, Namespace string
		Annotations     map[string]string
	}
	Spec struct {
		Ports []struct {
			Port     int
			Protocol string
		}
		Template struct {
			Spec struct{ Containers []struct{ Image string } }
		}
	}
}

func (r *chartResources) add(doc *chartResource, namespace string) error {
	id := doc.Metadata.Name
	if ns := doc.Metadata.Namespace; ns != "" && ns != namespace {
		return fmt.Errorf("%s/%s targets namespace %s, use .Release.Namespace", doc.Kind, id, ns)
	}
	switch doc.Kind {
	case "Namespace",
		"ClusterRole",
		"ClusterRoleBinding",
		"CustomResourceDefinition",
		"StorageClass",
		"PersistentVolume",
		"MutatingWebhookConfiguration",
		"ValidatingWebhookConfiguration":
		return fmt.Errorf("disable cluster-scoped %s/%s in local Helm values", doc.Kind, id)
	}
	if doc.Metadata.Annotations["helm.sh/hook"] != "" {
		return nil
	}
	switch doc.Kind {
	case "Deployment":
		r.deployments = append(r.deployments, id)
		for _, c := range doc.Spec.Template.Spec.Containers {
			r.images[id] = append(r.images[id], c.Image)
		}
	case "Service":
		r.services = append(r.services, id)
		for _, p := range doc.Spec.Ports {
			if p.Protocol == "" || p.Protocol == config.TCP {
				r.ports[id] = append(r.ports[id], p.Port)
			}
		}
	}
	return nil
}

func (r *chartResources) selectNames(name string, target *Release, requireService bool) error {
	for _, item := range []struct {
		kind  string
		field *string
		names []string
	}{
		{"deployment", &target.Deployment, r.deployments}, {"service", &target.Service, r.services},
	} {
		if *item.field == "" {
			switch {
			case slices.Contains(item.names, name):
				*item.field = name
			case slices.Contains(item.names, target.Name):
				*item.field = target.Name
			case len(item.names) == 1:
				*item.field = item.names[0]
			case item.kind == "service" && !requireService:
				continue
			}
		}
		if !slices.Contains(item.names, *item.field) {
			return fmt.Errorf("set helm.%s to a rendered name, found %v", item.kind, item.names)
		}
	}

	return nil
}

func (r *chartResources) check(target Release, servicePorts []config.Port, image imageReference) error {
	for _, p := range servicePorts {
		if p.Local != 0 && !slices.Contains(r.ports[target.Service], p.Port) {
			return fmt.Errorf("service %s does not expose TCP port %d", target.Service, p.Port)
		}
	}
	if image.repo != "" && !slices.Contains(r.images[target.Deployment], image.ref) &&
		!slices.Contains(r.images[target.Deployment], image.repo+":"+image.tag) {
		return fmt.Errorf(
			"deployment %s did not use the project image, check helm.imageKey or helm.repositoryKey and helm.tagKey",
			target.Deployment,
		)
	}

	return nil
}

// Reconcile runs only after the workspace namespace has been verified.
// A matching release name alone does not authorize an upgrade or uninstall.
func Reconcile(s *cluster.Target, current, previous map[string]Release) error {
	if len(previous) == 0 && len(current) == 0 {
		return nil
	}
	if s.Owner == "" || s.Namespace != "bothy-"+s.Owner {
		return errors.New("a Helm release requires a workspace namespace")
	}
	ctx := context.Background()
	scope := []string{"--kube-context", s.Context, "--namespace", s.Namespace}
	list := append(
		slices.Clone(scope),
		"list",
		"--short",
		"--deployed",
		"--failed",
		"--pending",
		"--uninstalling",
		"--max",
		"0",
	)
	all, err := command.Output(exec.CommandContext(ctx, "helm", list...))
	if err != nil {
		return err
	}
	if all == "" {
		return nil
	}
	cmd := exec.CommandContext(ctx, "helm", list...)
	cmd.Args = append(cmd.Args, "--selector", "bothy.dev/workspace="+s.Owner)
	owned, err := command.Output(cmd)
	if err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, r := range current {
		if slices.Contains(strings.Fields(all), r.Name) && !slices.Contains(strings.Fields(owned), r.Name) {
			return fmt.Errorf("refusing to upgrade unowned Helm release %s in %s", r.Name, s.Namespace)
		}
		wanted[r.Name] = true
	}
	for _, r := range previous {
		if !wanted[r.Name] && slices.Contains(strings.Fields(owned), r.Name) {
			uninstall := exec.CommandContext(ctx, "helm", scope...)
			uninstall.Args = append(uninstall.Args, "uninstall", r.Name, "--wait")
			if err = command.Run(uninstall); err != nil {
				return err
			}
		}
	}
	return nil
}
