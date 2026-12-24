package stack

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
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
