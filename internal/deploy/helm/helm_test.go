package helm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestChartResources(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{"namespace", "kind: Deployment\nmetadata: {name: app, namespace: other}", "targets namespace other"},
		{"cluster hook", "kind: ClusterRole\nmetadata: {name: role, annotations: {helm.sh/hook: pre-install}}", "cluster-scoped ClusterRole/role"},
		{"namespace hook", "kind: Service\nmetadata: {namespace: other, annotations: {helm.sh/hook: test}}", "targets namespace other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var resources chartResources
			if err := resources.read(tc.doc, "bothy-unit"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestChart(t *testing.T) {
	const chart = "oci://registry.example.org/charts/web"
	const rendered = `kind: Deployment
metadata: {name: web}
spec:
  template:
    spec:
      containers: [{name: web, image: 'web:dev'}]
---
kind: Service
metadata: {name: web}
spec:
  ports: [{port: 8080}]
`
	dir := t.TempDir()
	values := []string{filepath.Join(dir, "defaults.yaml"), filepath.Join(dir, "local.yaml")}
	for _, file := range values {
		if err := os.WriteFile(file, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ name, metadata, rendered, want string }{
		{"local build", "name: web\nversion: 1.2.3", rendered, ""},
		{"wrong chart", "name: other\nversion: 1.2.3", rendered, "does not match helm.chart"},
		{"wrong version", "name: web\nversion: 2.0.0", rendered, "does not match helm.version"},
		{"wrong port", "name: web\nversion: 1.2.3", strings.ReplaceAll(rendered, "8080", "8081"), "does not expose TCP port"},
		{"wrong image", "name: web\nversion: 1.2.3", strings.ReplaceAll(rendered, "web:dev", "other:dev"), "did not use the project image"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := t.TempDir()
			archive := filepath.Join(out, "charts", "web", "web.tgz")
			commands := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				switch strings.Join(cmd.Args, " ") {
				case "helm pull " + chart + " --version 1.2.3":
					return "", os.WriteFile(filepath.Join(cmd.Dir, "web.tgz"), nil, 0600)
				case "helm show chart " + archive:
					return tc.metadata, nil
				case "helm template site " + archive + " --namespace bothy-demo --skip-tests --values " +
					strings.Join(values, " --values ") + " --set-string image=web:dev":
					return tc.rendered, nil
				default:
					t.Fatalf("unexpected arguments %q", cmd.Args)
					return "", nil
				}
			}}
			build := true
			project := config.Project{
				Build: &build,
				Ports: []config.Port{{Port: 8080, Local: 8080}},
				Helm:  &config.Helm{Chart: chart, Release: "site", Version: "1.2.3", Values: values, ImageKey: "image"},
			}
			c := client{target: &cluster.Target{Out: out, Namespace: "bothy-demo", Commands: commands}}
			release, target, err := c.chart("web", &project, nil)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("chart() = %v, want %q", err, tc.want)
				}
				return
			}
			if err != nil || target.Service != "web" || target.Deployment != "web" || release["chartPath"] != archive {
				t.Fatalf("chart() = %v, %v, %v", release, target, err)
			}
		})
	}
}

func TestReleaseSettings(t *testing.T) {
	h := &config.Helm{RepositoryKey: "image.repository", TagKey: "image.tag"}
	img := projectImage("web", false, map[string]string{"newName": "registry.example.org/app", "digest": "sha256:abc"})
	release, _, err := releaseSettings(h, "./chart", "bothy-demo", img)
	if err != nil {
		t.Fatal(err)
	}
	values, ok := release["setValues"].(map[string]string)
	if !ok || values[h.RepositoryKey] != img.repo || values[h.TagKey] != "latest@sha256:abc" {
		t.Fatal(values)
	}
	img.repo = "web,unsafe=true"
	if _, _, err = releaseSettings(h, "./chart", "bothy-demo", img); err == nil {
		t.Fatal("accepted injected value")
	}
}
