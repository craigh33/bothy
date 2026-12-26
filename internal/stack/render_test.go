package stack

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/config"
)

func TestBuildSelection(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{false, true} {
		dir := t.TempDir()
		s := Stack{
			Target: cluster.Target{
				Root:      root,
				Dir:       dir,
				Out:       dir,
				Namespace: "bothy",
				Context:   "example",
				Backend:   "apple",
				Native:    true,
				Binary:    "/bin/bothy",
				Registry:  "127.0.0.1:5526",
			},
		}
		c, err := config.Read(filepath.Join(root, "examples/stack.yaml"), true)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Resolve(config.Options{Checkout: true}); err != nil {
			t.Fatal(err)
		}
		if err = s.Configure(c, live, nil); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "skaffold.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("- load")) != live || !bytes.Contains(data, []byte("custom:")) ||
			!bytes.Contains(data, []byte("- lambdas")) {
			t.Fatal(string(data))
		}
		if !slices.Contains(s.Plan.Addons, "aws-services") || s.Plan.Functions["echo"].Timeout != 30 {
			t.Fatal(s.Plan)
		}
	}
}
func TestConfigureInvalid(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range []string{
		"projects: {api: {image: nginx, ports: [{port: 80, localPort: 5432}]}}\naddons: [postgres]",
		"projects: {api: {image: nginx, ports: [{port: 80, protocol: UDP, localPort: 8080}]}}",
		"projects: {api: {image: nginx, port: 65536}}",
		"projects: {api: {image: nginx, pod: {containers: []}}}",
		"projects: {api: {image: nginx, container: {image: redis}}}",
		"projects: {api: {image: nginx, build: true, context: ./missing}}",
		"projects: {api: {image: nginx, deploy: false}}",
	} {
		dir := t.TempDir()
		file := filepath.Join(dir, "bothy.yaml")
		if err = os.WriteFile(file, []byte(spec), 0600); err != nil {
			t.Fatal(err)
		}
		c, err := config.Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Resolve(config.Options{File: file}); err != nil {
			t.Fatal(err)
		}
		s := Stack{Target: cluster.Target{Root: root, Dir: dir, Out: dir, Namespace: "bothy"}}
		if s.Configure(c, false, nil) == nil {
			t.Error(spec)
		}
	}
}

type existingBuildCase struct {
	name, mode, registry, wantErr string
}

func TestExistingBuildModes(t *testing.T) {
	for _, tc := range []existingBuildCase{
		{"published only", "", "", "--published"},
		{"registry required", cluster.ImageRegistry, "", "--registry"},
		{"registry", cluster.ImageRegistry, "registry.example.test/team", ""},
		{"local", cluster.ImageLocal, "", ""},
		{"minikube", cluster.ImageMinikube, "", ""},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc existingBuildCase) run(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	const projects = `projects:
  web: {context: ., build: true}
  worker: {context: ., ko: {main: .}, build: true}
  cgo: {context: ., cgoMain: ., build: true}
`
	if err := os.WriteFile(file, []byte(projects), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Resolve(config.Options{File: file}); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	target := cluster.Target{
		Root:      root,
		Out:       filepath.Join(dir, "out"),
		Namespace: "bothy-test",
		Backend:   cluster.Existing,
		Context:   "demo",
		ImageMode: tc.mode,
		Registry:  tc.registry,
		Binary:    "bothy",
	}
	s := Stack{Target: target}
	err = s.Configure(c, true, nil)
	if tc.wantErr != "" {
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("expected %q, got %v", tc.wantErr, err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(target.Out, "skaffold.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("push: true")) != (tc.mode == cluster.ImageRegistry) ||
		bytes.Contains(data, []byte("insecureRegistries")) {
		t.Fatalf("wrong push settings: %s", data)
	}
	wantHooks := 0
	if tc.mode == cluster.ImageMinikube {
		wantHooks = len(s.Plan.Build)
	}
	if bytes.Count(data, []byte("load-minikube")) != wantHooks {
		t.Fatalf("wrong hooks: %s", data)
	}
	if !bytes.Contains(data, []byte("docker:")) || !bytes.Contains(data, []byte("ko:")) ||
		!bytes.Contains(data, []byte("buildCommand:")) {
		t.Fatalf("missing builders: %s", data)
	}
}

func TestExistingBuildHooks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	target := cluster.Target{Backend: cluster.Existing, ImageMode: cluster.ImageMinikube, Root: dir}
	for _, live := range []bool{false, true} {
		r := renderer{Target: &target, live: live}
		if err := r.addBuild("web", &config.Project{Context: dir, Helm: &config.Helm{Chart: "./chart"}}); err != nil {
			t.Fatal(err)
		}
		if _, ok := r.artifacts[0]["hooks"]; ok != live {
			t.Fatalf("Helm build hooks: %v", r.artifacts)
		}
		p := config.Project{Image: "web:published", Platform: "linux/amd64"}
		if _, err := r.projectImage("web", dir, &p, false); err == nil {
			t.Fatal("enabled node image import")
		}
	}
}
