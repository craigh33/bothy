package workspace

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestSelectRuntimeManaged(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		name                       string
		options                    cluster.Options
		saved                      State
		provider, cluster, context string
	}{
		{"default", cluster.Options{}, State{}, "kind", "bothy-local", "kind-bothy-local"},
		{"saved", cluster.Options{}, State{Runtime: "kind", Cluster: "bothy-dev"}, "kind", "bothy-dev", "kind-bothy-dev"},
		{"named", cluster.Options{Runtime: "apple", Cluster: "demo"}, State{}, "apple", "bothy-demo", "bothy-demo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := Workspace{State: tc.saved}
			if err := w.SelectRuntime(tc.options); err != nil {
				t.Fatal(err)
			}
			if w.Provider != tc.provider || w.Backend != tc.provider || w.Cluster != tc.cluster ||
				w.Context != tc.context {
				t.Fatalf("provider %q, backend %q, cluster %q, context %q", w.Provider, w.Backend, w.Cluster, w.Context)
			}
		})
	}
}

func TestSelectRuntimeExisting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ambient.yaml")
	t.Setenv("KUBECONFIG", file)
	for _, tc := range []struct {
		options                 cluster.Options
		provider, context, mode string
	}{
		{cluster.Options{Runtime: "docker-desktop"}, "docker-desktop", "docker-desktop", cluster.ImageLocal},
		{cluster.Options{Runtime: "orbstack"}, "orbstack", "orbstack", cluster.ImageLocal},
		{cluster.Options{Runtime: "minikube", Context: "demo"}, "minikube", "demo", cluster.ImageMinikube},
		{cluster.Options{Context: "team"}, cluster.Existing, "team", ""},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			w := Workspace{State: State{Runtime: "kind", Cluster: "bothy-old"}}
			if err := w.SelectRuntime(tc.options); err != nil {
				t.Fatal(err)
			}
			if w.Provider != tc.provider || w.Backend != cluster.Existing || w.ImageMode != tc.mode {
				t.Fatalf("provider %q, backend %q, image mode %q", w.Provider, w.Backend, w.ImageMode)
			}
			if w.Cluster != tc.context || w.Context != tc.context || w.Kubeconfig != file {
				t.Fatalf("cluster %q, context %q, kubeconfig %q", w.Cluster, w.Context, w.Kubeconfig)
			}
		})
	}
}

func TestSelectRuntimeRegistry(t *testing.T) {
	const registry = "registry.local:5000/demo"
	home := t.TempDir()
	file := filepath.Join(home, "explicit.yaml")
	t.Setenv("KUBECONFIG", filepath.Join(home, "ambient.yaml"))
	w := Workspace{Home: home, File: filepath.Join(home, "bothy.yaml")}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	if err := w.SelectRuntime(cluster.Options{Context: "team", Kubeconfig: file, Registry: registry}); err != nil {
		t.Fatal(err)
	}
	if w.Registry != registry || w.ImageMode != cluster.ImageRegistry {
		t.Fatalf("registry %q, image mode %q", w.Registry, w.ImageMode)
	}
	w.ClusterID = "pinned"
	if err := w.beginLaunch(config.Config{Name: "demo"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(w.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(registry)) {
		t.Fatal("saved the registry in workspace state")
	}
	if _, err = w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	if err = w.SelectRuntime(cluster.Options{}); err != nil {
		t.Fatal(err)
	}
	if w.Context != "team" || w.Kubeconfig != file || w.ClusterID != "pinned" {
		t.Fatalf("restored context %q, kubeconfig %q, cluster ID %q", w.Context, w.Kubeconfig, w.ClusterID)
	}
	if w.Registry != "" || w.ImageMode != "" {
		t.Fatal("registry push enabled without explicit opt-in")
	}
}

func TestSelectRuntimeInvalid(t *testing.T) {
	for _, options := range []cluster.Options{
		{Runtime: "unknown"},
		{Runtime: "kind", Cluster: "Invalid!"},
		{Runtime: "kind", Context: "team"},
		{Runtime: "apple", Kubeconfig: "other.yaml"},
		{Runtime: "kind", Registry: "registry.local"},
		{Runtime: cluster.Existing},
		{Runtime: "orbstack", Cluster: "demo"},
	} {
		if err := new(Workspace).SelectRuntime(options); err == nil {
			t.Errorf("accepted %+v", options)
		}
	}
}

func TestSelectRuntimeMissingIdentity(t *testing.T) {
	for _, state := range []State{
		{Runtime: cluster.Existing, Cluster: "team", Phase: phaseRunning, Kubeconfig: "team.yaml"},
		{Runtime: cluster.Existing, Cluster: "team", CleanupPending: true, ClusterID: "pinned"},
		{Runtime: "orbstack", Phase: "stopped", ClusterID: "pinned", Kubeconfig: "team.yaml"},
	} {
		w := Workspace{State: state}
		if err := w.SelectRuntime(cluster.Options{}); err == nil || !strings.Contains(err.Error(), "missing saved") {
			t.Errorf("incomplete %s target in phase %q: %v", state.Runtime, state.Phase, err)
		}
	}
}

func TestSelectRuntimeStopped(t *testing.T) {
	w := Workspace{State: State{
		Runtime: cluster.Existing, Cluster: "team", Phase: "stopped",
		ClusterID: "pinned", Kubeconfig: filepath.Join(t.TempDir(), "team.yaml"),
	}}
	w.Owner, w.Namespace = "demo", "bothy-demo"
	w.Commands = &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
		if cmd.Args[1] != "config" {
			t.Fatalf("queried a retargeted cluster: %q", cmd.Args)
		}
		return `{"current-context":"team","clusters":[{"name":"team","cluster":{"server":"https://changed.invalid"}}]}`, nil
	}}
	if err := w.SelectRuntime(cluster.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := w.Verify(); err == nil || !strings.Contains(err.Error(), "another cluster") {
		t.Fatalf("Verify() after endpoint change: %v", err)
	}
	if w.ClusterID != "pinned" {
		t.Fatalf("lost cluster identity after down: %q", w.ClusterID)
	}
}
