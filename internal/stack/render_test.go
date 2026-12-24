package stack

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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
	c, err := Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Resolve(Options{File: file}); err != nil {
		t.Fatal(err)
	}
	s := Stack{Root: root, Dir: dir, Out: filepath.Join(dir, "out"), Owner: "abc", Namespace: "workshop", Context: "kind-workshop"}
	if err = s.Configure(c, false, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Plan.Stages, []string{"job-z-first", "job-a-last"}) || !slices.Equal(s.Plan.Addons, []string{"postgres", "unleash", "ministack", "lgtm"}) || !slices.Equal(s.Plan.Extensions, []string{"mail"}) {
		t.Fatal(s.Plan)
	}
	b, err := os.ReadFile(filepath.Join(s.Out, "skaffold.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("localPort: 5432")) || !bytes.Contains(b, []byte("localPort: 8025")) || !bytes.Contains(b, []byte("localPort: 8080")) {
		t.Fatal(string(b))
	}
	if _, err = exec.LookPath("kubectl"); err != nil {
		t.Skip("kubectl required for rendered labels")
	}
	for path, want := range map[string]string{"apps/api": "localhost:5099/test@sha256:", "addons/postgres": "postgres", "addons/lgtm": "bothy-vector-abc", "addons/mail": "axllent/mailpit:v1.27.0"} {
		b, err := exec.Command("kubectl", "kustomize", filepath.Join(s.Out, path)).CombinedOutput()
		if err != nil || !bytes.Contains(b, []byte(want)) || !bytes.Contains(b, []byte("bothy.dev/workspace: abc")) {
			t.Fatalf("%s: %v %s", path, err, b)
		}
	}
}
func TestBuildSelection(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, live := range []bool{false, true} {
		dir := t.TempDir()
		s := Stack{Root: root, Dir: dir, Out: dir, Namespace: "bothy", Context: "example", Backend: "apple", Native: true, Binary: "/bin/bothy", Registry: "127.0.0.1:5526"}
		c, err := Read(filepath.Join(root, "examples/stack.yaml"), true)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Resolve(Options{Checkout: true}); err != nil {
			t.Fatal(err)
		}
		if err = s.Configure(c, live, nil); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "skaffold.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("- load")) != live || !bytes.Contains(data, []byte("custom:")) || !bytes.Contains(data, []byte("- lambdas")) {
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
		c, err := Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Resolve(Options{File: file}); err != nil {
			t.Fatal(err)
		}
		s := Stack{Root: root, Dir: dir, Out: dir, Namespace: "bothy"}
		if s.Configure(c, false, nil) == nil {
			t.Error(spec)
		}
	}
}
