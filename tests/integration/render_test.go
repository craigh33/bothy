//go:build integration

package integration

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/craigh33/bothy/deployments"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/project/config"
)

func TestBuildSelection(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{false, true} {
		dir := t.TempDir()
		s := stack.Stack{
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
		c, err := config.Read(filepath.Join(root, "examples/checkout/stack.yaml"), true)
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

func TestConfigure(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "bothy.yaml")
	data := `projects:
  api: {image: 'localhost:5099/test@sha256:` + strings.Repeat("1", 64) + `', port: 80}
  disabled: {build: true, deploy: false, context: /missing}
jobs:
  z-first: {image: busybox, when: [api]}
  disabled-only: {image: busybox, when: [disabled]}
  a-last: {image: busybox}
flags: {welcome: true}
addons:
  postgres: {ports: []}
  lgtm: {}
  ministack: {}
  mail: {image: "axllent/mailpit:v1.27.0", ports: [{port: 8025, localPort: 8025}]}
`
	if err = os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Resolve(config.Options{File: file}); err != nil {
		t.Fatal(err)
	}
	s := stack.Stack{
		Target: cluster.Target{
			Commands:  command.Executor{Stdout: os.Stdout, Stderr: os.Stderr},
			Root:      root,
			Dir:       dir,
			Out:       filepath.Join(dir, "out"),
			Owner:     "abc",
			Namespace: "workshop",
			Context:   "kind-workshop",
		},
	}
	if err = s.Configure(c, false, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Plan.Stages, []string{"job-z-first", "job-a-last"}) ||
		!slices.Equal(s.Plan.Addons, []string{"postgres", "unleash", "ministack", "lgtm"}) ||
		!slices.Equal(s.Plan.Extensions, []string{"mail"}) {
		t.Fatal(s.Plan)
	}
	b, err := os.ReadFile(filepath.Join(s.Out, "skaffold.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("localPort: 5432")) || !bytes.Contains(b, []byte("localPort: 8025")) ||
		!bytes.Contains(b, []byte("localPort: 8080")) {
		t.Fatal(string(b))
	}
	if _, err = exec.LookPath("kubectl"); err != nil {
		t.Skip("kubectl required for rendered labels")
	}
	for path, want := range map[string]string{"apps/api": "localhost:5099/test@sha256:", "addons/postgres": "postgres:19-alpine", "addons/.postgres-16": "postgres:16-alpine", "addons/lgtm": "bothy-vector-abc", "addons/mail": "axllent/mailpit:v1.27.0"} {
		b, err := exec.Command("kubectl", "kustomize", filepath.Join(s.Out, path)).CombinedOutput()
		if err != nil || !bytes.Contains(b, []byte(want)) || !bytes.Contains(b, []byte("bothy.dev/workspace: abc")) {
			t.Fatalf("%s: %v %s", path, err, b)
		}
	}
}

func TestRenderExistingConnection(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "examples/existing-secret/bothy.yaml")
	cfg, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.Resolve(config.Options{File: file}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := stack.Stack{
		Target: cluster.Target{
			Root:      root,
			Out:       dir,
			Dir:       dir,
			Context:   "kind-shop",
			Namespace: "bothy-test",
			Owner:     "test",
		},
	}
	if err = s.Configure(cfg, false, nil); err != nil {
		t.Fatal(err)
	}
	if len(s.Plan.Addons)+len(s.Plan.Extensions)+len(s.Plan.Databases) != 0 {
		t.Fatal("unexpected provisioning", s.Plan)
	}
	for _, path := range []string{"apps/api", "job-verify/verify"} {
		data := runKind(t, root, "kubectl", "kustomize", filepath.Join(dir, path))
		for _, field := range []string{"secretKeyRef:", "name: orders-client", "key: uri", "name: MONGODB_URI"} {
			if !strings.Contains(data, field) || strings.Contains(data, "kind: Secret") {
				t.Fatalf("%s missing reference %s", path, field)
			}
		}
	}
}

func TestRenderDevelopmentPatch(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "examples/overlay/deploy/deployment.yaml")
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "examples/overlay/bothy.yaml")
	generated := filepath.Join(t.TempDir(), "generated")
	if err := os.Symlink(t.TempDir(), generated); err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{false, true} {
		cfg, err := config.Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = cfg.Resolve(config.Options{File: file}); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(generated, strconv.FormatBool(live))
		s := stack.Stack{Target: cluster.Target{
			Root: root, Out: dir, Dir: dir, Context: "kind-shop", Namespace: "bothy-test",
			Owner: "test", Commands: command.Executor{},
		}}
		if err = s.Configure(cfg, live, nil); err != nil {
			t.Fatal(err)
		}
		data := runKind(t, root, "kubectl", "kustomize", filepath.Join(dir, "apps/web"))
		observer, app, ok := strings.Cut(data, "name: observer")
		if !ok || strings.Contains(observer, "secretKeyRef") || !strings.Contains(observer, "value: observer") {
			t.Fatalf("unexpected sidecar %s", observer)
		}
		for _, field := range []string{"image: nginx:stable-alpine", "name: storefront", "value: local",
			"value: development", "name: MONGODB_URI", "secretKeyRef:", "name: orders-client", "key: uri"} {
			if !strings.Contains(app, field) {
				t.Fatalf("missing %s in %s", field, app)
			}
		}
	}
	if after, err := os.ReadFile(source); err != nil || !bytes.Equal(before, after) {
		t.Fatal("overlay changed", err)
	}
}

func TestRenderServiceCatalog(t *testing.T) {
	if _, err := exec.LookPath("kubectl"); err != nil {
		t.Skip("kubectl required for Kustomize builds")
	}
	root, err := deployments.Install(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name := range config.Services() {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "bothy.yaml")
			c := config.Config{
				Projects: map[string]*config.Project{"api": {Image: "nginx"}},
				Addons:   map[string]config.Addon{name: {}},
			}
			if err := c.Resolve(config.Options{File: file}); err != nil {
				t.Fatal(err)
			}
			s := stack.Stack{Target: cluster.Target{
				Root: root, Dir: dir, Out: filepath.Join(dir, "out"),
				Namespace: "catalog", Owner: "sample", Context: "kind-catalog",
			}}
			if err := s.Configure(c, false, nil); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(s.Plan.Addons, name) && !slices.Contains(s.Plan.Extensions, name) {
				t.Fatal("missing from deployment plan")
			}
			data, err := exec.Command("kubectl", "kustomize", filepath.Join(s.Out, "addons", name)).CombinedOutput()
			if err != nil || !bytes.Contains(data, []byte("kind: Service\n")) ||
				!bytes.Contains(data, []byte("name: "+name+"\n")) ||
				!bytes.Contains(data, []byte("bothy.dev/workspace: sample")) {
				t.Fatalf("render %s: %v\n%s", name, err, data)
			}
		})
	}
}
