package stack

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestDev(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := false
	runner := &mocks.MockRunner{RunFunc: func(cmd *exec.Cmd) error {
		if cmd.Cancel == nil || cmd.WaitDelay != 0 {
			t.Fatal("expected graceful interruption without forcing cleanup to exit")
		}
		if ready != (cmd.Args[1] == devAction) {
			t.Fatalf("unexpected readiness before %v", cmd.Args)
		}
		if ready {
			if slices.Contains(cmd.Args, "--cleanup=false") || slices.Contains(cmd.Args, "--no-prune") {
				t.Fatalf("ordinary dev changed cleanup flags: %v", cmd.Args)
			}
			cancel()
		}
		return nil
	}}
	runner.RunStartedFunc = func(cmd *exec.Cmd, started func()) error {
		started()
		return runner.Run(cmd)
	}
	s := Stack{Target: cluster.Target{Commands: runner}, Plan: Plan{Stages: []string{"job-init"}}}
	if err := s.Dev(ctx, func() { ready = true }); !errors.Is(err, context.Canceled) {
		t.Fatalf("dev ended with %v", err)
	}
	if err := s.Dev(ctx, nil); !errors.Is(err, context.Canceled) || len(runner.RunCalls()) != 2 {
		t.Fatalf("started a canceled session: %v", err)
	}
}

func TestWatch(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan struct{})
	runner := &mocks.MockRunner{RunFunc: func(cmd *exec.Cmd) error {
		if cmd.Cancel == nil || cmd.WaitDelay <= 0 {
			t.Fatal("expected graceful cancellation with a timeout")
		}
		select {
		case <-ready:
			if cmd.Args[1] != "dev" {
				t.Fatal("watch ready during a prerequisite job")
			}
			cancel()
		default:
			if cmd.Args[1] == "dev" {
				t.Fatal("watch not ready before dev")
			}
		}
		return nil
	}}
	runner.RunStartedFunc = func(cmd *exec.Cmd, started func()) error {
		started()
		return runner.Run(cmd)
	}
	s := Stack{
		Target: cluster.Target{Commands: runner, Context: "test", Owner: "team"},
		Plan:   Plan{Stages: []string{"job-init", "job-seed"}, Releases: map[string]helm.Release{"web": {}}},
	}
	if err := s.Watch(ctx, ready); !errors.Is(err, context.Canceled) {
		t.Fatalf("watch ended with %v", err)
	}
	if err := s.Watch(ctx, make(chan struct{})); !errors.Is(err, context.Canceled) {
		t.Fatalf("started a canceled watch: %v", err)
	}
	want := []string{
		"skaffold run -m job-init --kube-context test -f skaffold.yaml",
		"skaffold run -m job-seed --kube-context test -f skaffold.yaml",
		"skaffold dev -m local-dev --kube-context test --label bothy.dev/workspace=team " +
			"--port-forward=off --trigger=polling --cleanup=false --no-prune -f skaffold.yaml",
	}
	var got []string
	for _, call := range runner.RunCalls() {
		got = append(got, strings.Join(call.Cmd.Args, " "))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected commands: %v", got)
	}
}

func TestDevStartFailure(t *testing.T) {
	failed := errors.New("cannot start skaffold")
	runner := &mocks.MockRunner{RunStartedFunc: func(*exec.Cmd, func()) error { return failed }}
	s := Stack{Target: cluster.Target{Commands: runner}}
	if err := s.Dev(t.Context(), func() { t.Error("reported a failed start as successful") }); !errors.Is(err, failed) {
		t.Fatal(err)
	}
}

func TestWatchFailure(t *testing.T) {
	failed := errors.New("child failed")
	for _, tc := range []struct {
		name         string
		runErr, want error
	}{
		{"interrupted prerequisite", nil, context.Canceled},
		{"failed while stopping", failed, failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			runner := &mocks.MockRunner{RunFunc: func(*exec.Cmd) error {
				cancel()
				return tc.runErr
			}}
			s := Stack{Target: cluster.Target{Commands: runner}, Plan: Plan{Stages: []string{"job-init"}}}
			ready := make(chan struct{})
			if err := s.Watch(ctx, ready); !errors.Is(err, tc.want) || len(runner.RunCalls()) != 1 {
				t.Fatalf("watch: %v, commands: %v", err, runner.RunCalls())
			}
			select {
			case <-ready:
				t.Fatal("watch ready after a failed prerequisite")
			default:
			}
		})
	}
}

func TestSkaffoldDelete(t *testing.T) {
	const config = `metadata: {name: job-init}
deploy: {kubectl: {hooks: {before: [job]}}}
---
metadata: {name: local-dev}
build: {artifacts: [{image: web}]}
manifests: {hooks: {after: [load]}, kustomize: {paths: [apps]}}
deploy:
  kubeContext: test
  kubectl: {hooks: {after: [lambdas]}, defaultNamespace: bothy-team}
  helm: {releases: [{name: site}]}
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, skaffoldFile), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	runner := &mocks.MockRunner{RunFunc: func(*exec.Cmd) error { return nil }}
	s := Stack{
		Target: cluster.Target{Commands: runner, Root: dir, Out: dir, Context: "test", Backend: cluster.Existing},
		Plan: Plan{
			Build:    []string{"web"},
			Stages:   []string{"job-init"},
			Releases: map[string]helm.Release{"site": {}},
		},
	}
	if err := s.Skaffold("delete"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "delete.yaml")
	want := []string{"skaffold", "delete", "-m", "local-dev", "--kube-context", "test", "-f", file}
	calls := runner.RunCalls()
	if len(calls) != 1 || !slices.Equal(calls[0].Cmd.Args, want) || calls[0].Cmd.Dir != dir {
		t.Fatalf("unexpected commands: %v", calls)
	}
	s.Context = "other"
	if err := s.Skaffold("delete"); err == nil || len(runner.RunCalls()) != 1 {
		t.Fatal("accepted a stale cleanup target")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"build:", "hooks:", "job-init"} {
		if bytes.Contains(data, []byte(key)) {
			t.Fatalf("unwanted %q in %s", key, data)
		}
	}
	for _, key := range []string{"name: local-dev", "name: site", "kustomize:", "defaultNamespace: bothy-team"} {
		if !bytes.Contains(data, []byte(key)) {
			t.Fatalf("missing %q in %s", key, data)
		}
	}
}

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
					want = append(want, "--port-forward=off")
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
