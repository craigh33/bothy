package stack

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

type Helm struct {
	Chart         string
	Repo          string
	Version       string
	Values        []string
	Release       string
	Deployment    string
	Service       string
	ImageKey      string `yaml:"imageKey"`
	RepositoryKey string `yaml:"repositoryKey"`
	TagKey        string `yaml:"tagKey"`
}

var chartName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
var chartPath = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)*$`)
var helmKey = regexp.MustCompile(`^[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)*$`)

// Resource names can differ from the project key. Keep them with the workspace
// so commands still target the deployed chart after the config file changes.
type Release struct {
	Name       string `json:"name"`
	Deployment string `json:"deployment,omitempty"`
	Service    string `json:"service,omitempty"`
}

func (s *Stack) chart(name string, p *Project, image map[string]string) (object, Release, error) {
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
	chart := h.Chart
	if h.Version != "" {
		// Fetch into the launch directory once. Preflight, Skaffold and every
		// dev upgrade must use the same package, even if the tag moves.
		dir := filepath.Join(s.Out, "charts", name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, target, err
		}
		pull := []string{"pull", chart, "--version", h.Version}
		if h.Repo != "" {
			pull = append(pull, "--repo", h.Repo)
		}
		cmd := exec.Command("helm", pull...)
		cmd.Dir = dir
		if _, err := output(cmd); err != nil {
			return nil, target, fmt.Errorf("pull %s version %s: %w", chart, h.Version, err)
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			return nil, target, err
		}
		if len(files) != 1 || !files[0].Type().IsRegular() || !strings.HasSuffix(files[0].Name(), ".tgz") {
			return nil, target, errors.New("expected one Helm chart archive")
		}
		chart = filepath.Join(dir, files[0].Name())
		metadata, err := output(exec.Command("helm", "show", "chart", chart))
		if err != nil {
			return nil, target, err
		}
		var packaged struct{ Name, Version string }
		if err := yaml.Unmarshal([]byte(metadata), &packaged); err != nil {
			return nil, target, err
		}
		if packaged.Version != h.Version {
			return nil, target, fmt.Errorf("downloaded chart version %q does not match helm.version %q", packaged.Version, h.Version)
		}
		if !strings.HasPrefix(h.Chart, "https://") && packaged.Name != filepath.Base(h.Chart) {
			return nil, target, fmt.Errorf("downloaded chart %q does not match helm.chart %q", packaged.Name, h.Chart)
		}
	} else if info, err := os.Stat(filepath.Join(chart, "Chart.yaml")); err != nil || !info.Mode().IsRegular() {
		return nil, target, fmt.Errorf("expected Chart.yaml in helm.chart %s", chart)
	}
	args := []string{"template", h.Release, chart, "--namespace", s.Namespace, "--skip-tests"}
	for _, v := range h.Values {
		args = append(args, "--values", v)
	}
	release := object{"name": h.Release, "namespace": s.Namespace, "chartPath": chart, "skipTests": true, "skipBuildDependencies": true, "wait": true}
	if len(h.Values) > 0 {
		release["valuesFiles"] = h.Values
	}
	repo, tag := image["newName"], image["newTag"]
	if *p.Build {
		// Skaffold's Helm post-renderer replaces this artifact with its built reference.
		repo, tag = name, "dev"
	}
	ref := repo + ":" + tag
	if digest := image["digest"]; digest != "" {
		ref = repo + "@" + digest
		tag = "latest@" + digest
	}
	if repo != "" {
		set := map[string]string{h.RepositoryKey: repo, h.TagKey: tag}
		if h.ImageKey != "" {
			set = map[string]string{h.ImageKey: ref}
		}
		release["setValues"] = set
		for k, v := range set {
			if strings.ContainsAny(v, ",\\{}") {
				return nil, target, errors.New("invalid Helm image reference")
			}
			args = append(args, "--set-string", k+"="+v)
		}
	}
	// Identify the actual resource names and check the values before changing
	// a running workspace. Helm owns rendering again on each development update.
	rendered, err := output(exec.Command("helm", args...))
	if err != nil {
		return nil, target, err
	}
	dec := yaml.NewDecoder(strings.NewReader(rendered))
	var deployments, services []string
	ports := map[string][]int{}
	images := map[string][]string{}
	for {
		var doc struct {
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
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, target, err
		}
		id := doc.Metadata.Name
		if ns := doc.Metadata.Namespace; ns != "" && ns != s.Namespace {
			return nil, target, fmt.Errorf("%s/%s targets namespace %s, use .Release.Namespace", doc.Kind, id, ns)
		}
		switch doc.Kind {
		case "Namespace", "ClusterRole", "ClusterRoleBinding", "CustomResourceDefinition", "StorageClass", "PersistentVolume", "MutatingWebhookConfiguration", "ValidatingWebhookConfiguration":
			return nil, target, fmt.Errorf("disable cluster-scoped %s/%s in local Helm values", doc.Kind, id)
		}
		if doc.Metadata.Annotations["helm.sh/hook"] != "" {
			continue
		}
		switch doc.Kind {
		case "Deployment":
			deployments = append(deployments, id)
			for _, c := range doc.Spec.Template.Spec.Containers {
				images[id] = append(images[id], c.Image)
			}
		case "Service":
			services = append(services, id)
			for _, p := range doc.Spec.Ports {
				if p.Protocol == "" || p.Protocol == "TCP" {
					ports[id] = append(ports[id], p.Port)
				}
			}
		}
	}
	for _, item := range []struct {
		kind  string
		field *string
		names []string
	}{
		{"deployment", &target.Deployment, deployments}, {"service", &target.Service, services},
	} {
		if *item.field == "" {
			switch {
			case slices.Contains(item.names, name):
				*item.field = name
			case slices.Contains(item.names, h.Release):
				*item.field = h.Release
			case len(item.names) == 1:
				*item.field = item.names[0]
			case item.kind == "service" && len(p.Ports) == 0:
				continue
			}
		}
		if !slices.Contains(item.names, *item.field) {
			return nil, target, fmt.Errorf("set helm.%s to a rendered name, found %v", item.kind, item.names)
		}
	}
	for _, p := range p.Ports {
		if p.Local != 0 && !slices.Contains(ports[target.Service], p.Port) {
			return nil, target, fmt.Errorf("Service %s does not expose TCP port %d", target.Service, p.Port)
		}
	}
	if repo != "" && !slices.Contains(images[target.Deployment], ref) && !slices.Contains(images[target.Deployment], repo+":"+tag) {
		return nil, target, fmt.Errorf("Deployment %s did not use the project image, check helm.imageKey or helm.repositoryKey and helm.tagKey", target.Deployment)
	}
	return release, target, nil
}

// ReconcileReleases runs only after the workspace namespace has been verified.
// A matching release name alone does not authorize an upgrade or uninstall.
func (s *Stack) ReconcileReleases(previous map[string]Release) error {
	if len(previous) == 0 && len(s.Plan.Releases) == 0 {
		return nil
	}
	if s.Owner == "" || s.Namespace != "bothy-"+s.Owner {
		return errors.New("Helm requires a workspace namespace")
	}
	scope := []string{"--kube-context", s.Context, "--namespace", s.Namespace}
	list := append(slices.Clone(scope), "list", "--short", "--deployed", "--failed", "--pending", "--uninstalling", "--max", "0")
	all, err := output(exec.Command("helm", list...))
	if err != nil {
		return err
	}
	if all == "" {
		return nil
	}
	owned, err := output(exec.Command("helm", append(list, "--selector", "bothy.dev/workspace="+s.Owner)...))
	if err != nil {
		return err
	}
	wanted := map[string]bool{}
	for _, r := range s.Plan.Releases {
		if slices.Contains(strings.Fields(all), r.Name) && !slices.Contains(strings.Fields(owned), r.Name) {
			return fmt.Errorf("refusing to upgrade unowned Helm release %s in %s", r.Name, s.Namespace)
		}
		wanted[r.Name] = true
	}
	for _, r := range previous {
		if !wanted[r.Name] && slices.Contains(strings.Fields(owned), r.Name) {
			if err = Run(exec.Command("helm", append(scope, "uninstall", r.Name, "--wait")...)); err != nil {
				return err
			}
		}
	}
	return nil
}
