package stack

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestResolveHelm(t *testing.T) {
	for _, tc := range []struct{ name, spec, want string }{
		{"chart", "helm: {}", "helm.chart"},
		{"overlay", "helm: {chart: .}, overlay: deploy", "overlay"},
		{"runtime", "helm: {chart: .}, env: {MODE: dev}", "helm.values"},
		{"connection", "helm: {chart: .}, connect: [postgres]", "helm.values"},
		{"keys", "helm: {chart: ., imageKey: image, tagKey: tag}", "helm.imageKey"},
		{"release", "helm: {chart: ., release: BAD}", "helm.release"},
		{"values", "helm: {chart: ., values: ['']}", "helm.values[0]"},
		{"unknown", "helm: {chart: ., value: []}", "field value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "bothy.yaml")
			if err := os.WriteFile(file, []byte("projects: {web: {"+tc.spec+"}}"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Read(file, false)
			if err == nil {
				err = cfg.Resolve(Options{File: file})
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s, got %v", tc.want, err)
			}
		})
	}
}

func TestConfigureHelm(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("requires helm")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, project, want string
		local               bool
	}{
		{"chart", "helm: {chart: chart, values: [values/common.yaml, values/local.yaml]}", "", false},
		{"build", "context: site, build: false, helm: {chart: chart}", "", true},
		{"published", "image: registry:5000/nginx:dev, helm: {chart: chart, release: edge}", "", false},
		{"port", "helm: {chart: chart}, port: 9090", "TCP port 9090", false},
		{"missing", "helm: {chart: chart, values: [missing.yaml]}", "missing.yaml", false},
		{"typo", "image: nginx, helm: {chart: chart, tagKey: other}", "did not use", false},
		{"deployment", "helm: {chart: chart, deployment: other}", "helm.deployment", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS(filepath.Join(root, "examples/helm"))); err != nil {
				t.Fatal(err)
			}
			if err := os.CopyFS(filepath.Join(dir, "site"), os.DirFS(filepath.Join(root, "examples/site"))); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "bothy.yaml")
			if err := os.WriteFile(file, []byte("projects: {web: {"+tc.project+"}}"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Read(file, false)
			if err != nil {
				t.Fatal(err)
			}
			opt := Options{File: file}
			if tc.name == "chart" || tc.local {
				opt.Services = []string{"web"}
			}
			if err = cfg.Resolve(opt); err != nil {
				t.Fatal(err)
			}
			s := Stack{Root: root, Owner: "test", Namespace: "bothy-test", Out: filepath.Join(dir, "out"), Backend: "kind"}
			err = s.Configure(cfg, true, nil)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("expected %s, got %v", tc.want, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			release := s.Plan.Releases["web"]
			if release.Service != release.Name+"-site" || release.Deployment != release.Service || slices.Contains(s.Plan.Build, "web") != tc.local {
				t.Fatal(s.Plan)
			}
			data, err := os.ReadFile(filepath.Join(s.Out, "skaffold.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var pipeline struct {
				Deploy struct {
					Helm struct {
						Releases []struct {
							ChartPath string            `yaml:"chartPath"`
							Values    []string          `yaml:"valuesFiles"`
							Set       map[string]string `yaml:"setValues"`
							Namespace string
						}
					}
				}
			}
			if err = yaml.Unmarshal(data, &pipeline); err != nil || len(pipeline.Deploy.Helm.Releases) != 1 {
				t.Fatal(err, string(data))
			}
			r := pipeline.Deploy.Helm.Releases[0]
			if r.ChartPath != filepath.Join(dir, "chart") || r.Namespace != "bothy-test" || strings.Contains(string(data), "kubectl:") {
				t.Fatal(string(data))
			}
			switch tc.name {
			case "chart":
				if len(r.Set) > 0 || !slices.Equal(r.Values, []string{filepath.Join(dir, "values/common.yaml"), filepath.Join(dir, "values/local.yaml")}) {
					t.Fatal(r)
				}
			case "build":
				if r.Set["image.repository"] != "web" {
					t.Fatal(r)
				}
			case "published":
				if r.Set["image.repository"] != "registry:5000/nginx" || r.Set["image.tag"] != "dev" || release.Name != "edge" {
					t.Fatal(r)
				}
			}
		})
	}
}
