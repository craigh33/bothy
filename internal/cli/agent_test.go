package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/approval"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestAgentFlags(t *testing.T) {
	for _, args := range [][]string{
		{"dev", "--agent"},
		{"dev", "--agent", "--watch-config"},
		{"ports", "--agent", "--repair"},
		{"trust", "grant", "--agent"},
		{"shell", "--agent", "web"},
		{"enable", "--agent", "web"},
	} {
		cmd := &invocation{}
		if err := cmd.parse(args[0], args[1:]); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	for _, action := range []string{"up", "down", "ports", "status", "wait", "restart"} {
		args := []string{"--agent"}
		if action == actionRestart {
			args = append(args, "web")
		}
		cmd := &invocation{}
		if err := cmd.parse(action, args); err != nil || !cmd.agent {
			t.Fatalf("%s: %v", action, err)
		}
	}
}

func TestAgentAccess(t *testing.T) {
	review := approval.Review{Approved: true}
	review.Current.Commands = []string{"up", "restart"}
	review.Current.Plan.Services = []workspace.ServiceSelection{{Name: "web", Enabled: true}, {Name: "disabled"}}
	if err := agentAccess(review, actionRestart, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"disabled", "other"} {
		if err := agentAccess(review, actionRestart, []string{name}); err == nil {
			t.Fatalf("approved restart of %s", name)
		}
	}
	if err := agentAccess(review, actionDown, nil); err == nil {
		t.Fatal("action outside grant")
	}
	review.Approved = false
	if err := agentAccess(review, actionUp, nil); err == nil {
		t.Fatal("approved an untrusted request")
	}
}

func TestAgentCommands(t *testing.T) {
	revoked := errors.New("approval revoked")
	attempts := 0
	commands := agentCommands{
		check: func() error {
			if attempts != 0 {
				return revoked
			}
			return nil
		},
		delegate: &mocks.MockRunner{RunFunc: func(_ *exec.Cmd) error {
			attempts++
			return nil
		}},
	}
	if err := commands.Run(&exec.Cmd{Args: []string{"skaffold", "run", "-m", "migrate"}}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"helm", "pull"}, {"skaffold", "run"}, {"kubectl", "apply"}, {"kubectl", "delete"}, {"kubectl", "rollout", "restart"},
	} {
		if err := commands.Run(&exec.Cmd{Args: args}); !errors.Is(err, revoked) {
			t.Fatalf("ran %v after revocation", args)
		}
	}
	if _, err := commands.Output(&exec.Cmd{Args: []string{"helm", "template"}}); !errors.Is(err, revoked) {
		t.Fatal("rendered after revocation")
	}
	if err := commands.RunStarted(&exec.Cmd{}, func() { t.Fatal("started a dev session") }); err == nil {
		t.Fatal("allowed a watcher")
	}
	if attempts != 1 {
		t.Fatal("command escaped the check")
	}
}

func TestAgentEnvironment(t *testing.T) {
	for _, key := range []string{"KIND_CONFIG", "SKAFFOLD_DEFAULT_REPO", "HELM_KUBECONTEXT", "DOCKER_HOST"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "sensitive")
			if err := agentEnvironment(); err == nil || strings.Contains(err.Error(), "sensitive") {
				t.Fatal("unsafe override or diagnostic", err)
			}
		})
	}
}

func TestRunAgent(t *testing.T) {
	for key := range strings.FieldsSeq("BOTHY_CLUSTER_ID BOTHY_IMAGE_MODE BOTHY_CLUSTER_DIR KUBECONFIG EXPECTED_K8S_CONTEXT SELECTED_CLUSTER_NAME KIND_CLUSTER_NAME BOTHY_WORKSPACE BOTHY_CLUSTER BOTHY_IMAGE_BACKEND BOTHY_LOCAL_REGISTRY K8S_NAMESPACE BOTHY_ROOT DEV_SELECTION") {
		t.Setenv(key, os.Getenv(key))
	}
	tools := t.TempDir()
	t.Setenv("PATH", tools)
	for _, tool := range []string{"kubectl", "kustomize", "skaffold", "docker", "kind"} {
		if err := os.WriteFile(filepath.Join(tools, tool), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "bothy.yaml")
	if err := os.WriteFile(file, []byte("name: shop\nprojects: {web: {image: nginx}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := invocation{agent: true, target: cluster.Options{Runtime: "kind"}}
	cmd.opt.File = file
	w := workspace.Workspace{Home: t.TempDir(), File: file}
	if err := w.Inspect("", ""); err != nil {
		t.Fatal(err)
	}
	var saved *approval.Request
	lookup := func() (approval.Review, error) {
		plan, err := workspace.Preview(w.Home, "", w.Namespace, cmd.opt, cmd.target)
		if err != nil {
			return approval.Review{}, err
		}
		review := approval.Review{
			Approved: true,
			Current:  approval.Request{Plan: plan, Commands: []string{"up", "down"}},
		}
		if saved == nil {
			saved = &review.Current
		} else if err := saved.Recheck(review); err != nil {
			return approval.Review{}, err
		}
		return review, nil
	}
	deployed := false
	w.Commands = &mocks.MockRunner{
		OutputFunc: func(c *exec.Cmd) (string, error) {
			switch {
			case c.Args[0] == "kind":
				return "bothy-local", nil
			case c.Args[0] == "docker":
				return "", nil
			case c.Args[1] == "config":
				return `{"contexts":[{"name":"kind-bothy-local","context":{"cluster":"kind-bothy-local"}}]}`, nil
			case slices.Contains(c.Args, "namespace"):
				return w.Owner, nil
			}
			t.Fatalf("unexpected query %v", c.Args)
			return "", nil
		},
		RunFunc: func(c *exec.Cmd) error {
			if c.Args[0] == "skaffold" {
				deployed = true
			}
			return nil
		},
	}
	if err := cmd.runAgent(&w, actionUp, nil, lookup); err != nil {
		t.Fatal(err)
	}
	if err := w.Inspect("", ""); err != nil || !deployed || w.State.Phase != "running" || w.State.ApprovalID == "" {
		t.Fatal(w.State, err)
	}
}

func TestRunAgentStaleLaunch(t *testing.T) {
	cmd := invocation{agent: true}
	var w workspace.Workspace
	w.State.ApprovalID = "other"
	for _, action := range []string{actionWait, actionStatus, actionDown, actionPorts} {
		err := cmd.runAgent(&w, action, nil, func() (approval.Review, error) {
			return approval.Review{Approved: true, Current: approval.Request{Commands: []string{action}}}, nil
		})
		if err == nil || !strings.Contains(err.Error(), "saved launch") {
			t.Fatalf("stale %s launch was accepted: %v", action, err)
		}
	}
}
