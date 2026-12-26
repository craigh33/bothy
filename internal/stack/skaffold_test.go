package stack

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestSkaffoldRender(t *testing.T) {
	const manifest = "apiVersion: v1\nkind: Service\n---\napiVersion: apps/v1\nkind: Deployment\n"
	offline := errors.New("render failed")
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"manifests only", nil, manifest},
		{"no partial output", offline, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "rendered.yaml")
			runner := &mocks.MockRunner{RunFunc: func(cmd *exec.Cmd) error {
				want := []string{
					"skaffold", "render", "--offline", "--digest-source=none",
					"--output", file, "-f", filepath.Join(dir, "skaffold.yaml"),
				}
				if !slices.Equal(cmd.Args, want) || cmd.Dir != dir || cmd.Stdout != os.Stderr {
					t.Fatalf("unexpected render command: %v", cmd)
				}
				if err := os.WriteFile(file, []byte(manifest), 0600); err != nil {
					t.Fatal(err)
				}
				return tc.err
			}}
			s := Stack{Target: cluster.Target{Commands: runner, Root: dir, Out: dir}}
			var out bytes.Buffer
			if err := s.render(&out); !errors.Is(err, tc.err) || out.String() != tc.want {
				t.Fatalf("render: %v, output %q", err, out.String())
			}
		})
	}
}

func TestHookRequiresPinnedContext(t *testing.T) {
	t.Setenv("BOTHY_CLUSTER", cluster.Existing)
	t.Setenv("SELECTED_CLUSTER_NAME", "team")
	for _, tc := range []struct{ id, context string }{{"", "team"}, {"saved", "other"}} {
		t.Setenv("BOTHY_CLUSTER_ID", tc.id)
		t.Setenv("EXPECTED_K8S_CONTEXT", tc.context)
		err := Hook([]string{"load-minikube", "web"}, nil)
		if err == nil || !strings.Contains(err.Error(), "Kubernetes target") {
			t.Fatalf("expected a target error, got %v", err)
		}
	}
}

func TestSkaffoldExisting(t *testing.T) {
	const registry = "registry.example.test/team"
	for _, tc := range []struct {
		name, mode string
		build      bool
		flags      []string
	}{
		{"published", "", false, nil},
		{"published with registry", cluster.ImageRegistry, false, nil},
		{"local", cluster.ImageLocal, true, []string{"--digest-source=tag"}},
		{"minikube", cluster.ImageMinikube, true, []string{"--digest-source=tag", "--cache-artifacts=false"}},
		{"remote", cluster.ImageRegistry, true, []string{"--default-repo", registry}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &mocks.MockRunner{RunFunc: func(*exec.Cmd) error { return nil }}
			s := Stack{
				Target: cluster.Target{
					Commands:  cmd,
					Backend:   cluster.Existing,
					Context:   "team",
					ImageMode: tc.mode,
					Registry:  registry,
				},
			}
			if tc.build {
				s.Plan.Build = []string{"web"}
			}
			for _, action := range []string{"dev", "run"} {
				if err := s.Skaffold(action); err != nil {
					t.Fatal(err)
				}
				want := append([]string{"skaffold", action, "-m", "local-dev", "--kube-context", "team"}, tc.flags...)
				if action == "dev" {
					want = append(want, "--port-forward=user")
				}
				want = append(want, "-f", "skaffold.yaml")
				calls := cmd.RunCalls()
				got := calls[len(calls)-1].Cmd.Args
				if !slices.Equal(got, want) {
					t.Fatalf("unexpected command %s, want %s", got, want)
				}
			}
		})
	}
}
