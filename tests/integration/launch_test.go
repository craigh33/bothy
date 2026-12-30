//go:build integration

package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cli"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/host/store"
)

// Fail before cluster setup and check that the next launch can take both locks.
func TestFailedLaunch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BOTHY_HOME", home)
	t.Setenv("PATH", t.TempDir())
	for _, key := range []string{"KUBECONFIG", "EXPECTED_K8S_CONTEXT", "SELECTED_CLUSTER_NAME", "KIND_CLUSTER_NAME", "BOTHY_WORKSPACE", "BOTHY_CLUSTER", "BOTHY_IMAGE_BACKEND", "BOTHY_LOCAL_REGISTRY", "K8S_NAMESPACE", "BOTHY_ROOT", "DEV_SELECTION"} {
		t.Setenv(key, os.Getenv(key))
	}
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	if err := os.WriteFile(
		file,
		[]byte("name: demo\nprojects: {web: {context: missing, build: true}}\n"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	app := cli.App{Commands: command.Executor{Stdout: os.Stdout, Stderr: os.Stderr}}
	err := app.Run([]string{"up", "--runtime", "kind", "-f", file})
	if err == nil || !strings.Contains(err.Error(), "missing build context") {
		t.Fatalf("launch: %v", err)
	}
	paths, err := filepath.Glob(filepath.Join(home, "stacks", "*", "launch.lock"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("launch locks %v: %v", paths, err)
	}
	for _, path := range append(paths, filepath.Join(home, "setup.lock")) {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
		lock, err := store.Lock(path, true)
		if err != nil {
			t.Fatal(err)
		}
		if err := lock.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
