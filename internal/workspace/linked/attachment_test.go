package linked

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
	"github.com/craigh33/bothy/tests/mocks"
)

const (
	declaration = `name: shop
projects:
  web: {image: nginx:stable-alpine, port: 80}
external:
  payments: {owner: linked, context: team-dev, namespace: billing, deployment: api, container: api}
`
	teamDeployment = `{
  "metadata":{"name":"api","namespace":"billing","uid":"team-uid"},
  "spec":{"replicas":2,"selector":{"matchLabels":{"tier":"web","app":"payments"}},
          "template":{"spec":{"containers":[{"name":"api"},{"name":"sidecar"}]}}},
  "status":{"readyReplicas":2}
}`
)

func fixture(t *testing.T, runner *mocks.MockRunner) (Link, cluster.Options) {
	t.Helper()
	w := &workspace.Workspace{Home: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
	w.Commands = runner
	if err := os.WriteFile(w.File, []byte(declaration), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "team.yaml")
	if err := os.WriteFile(file, []byte("credential-marker"), 0600); err != nil {
		t.Fatal(err)
	}
	path, err := filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	return Link{dir: filepath.Join(t.TempDir(), "private"), name: "payments", w: w},
		cluster.Options{Context: "team-dev", Kubeconfig: path}
}

func TestRequireExplicitTarget(t *testing.T) {
	runner := &mocks.MockRunner{}
	l, opt := fixture(t, runner)
	for _, wrong := range []cluster.Options{{Context: opt.Context}, {Context: "other", Kubeconfig: opt.Kubeconfig}} {
		if _, err := l.Attach(t.Context(), wrong); err == nil || len(runner.OutputCalls()) != 0 {
			t.Fatal("trusted file and matching context required", err)
		}
	}
	if _, err := l.Open(t.Context()); err == nil || len(runner.OutputCalls()) != 0 {
		t.Fatal("opened without local attachment", err)
	}
}

func TestAttachment(t *testing.T) {
	t.Setenv("KUBECONFIG", "unrelated")
	runner := &mocks.MockRunner{}
	l, opt := fixture(t, runner)
	prefix := []string{"kubectl", "--kubeconfig", opt.Kubeconfig, "--context", "team-dev", "--namespace", "billing"}
	assertCommand := func(cmd *exec.Cmd, want ...string) {
		t.Helper()
		if !slices.Equal(cmd.Args, slices.Concat(prefix, want)) {
			t.Fatalf("unexpected command %v", cmd.Args)
		}
	}
	runner.OutputFunc = func(cmd *exec.Cmd) (string, error) {
		assertCommand(cmd, "get", "deployment/api", "-o", "json", "--request-timeout=8s")
		return teamDeployment, nil
	}
	ctx := t.Context()
	if _, err := l.Attach(ctx, opt); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(l.path()); err != nil || strings.Contains(string(b), "credential-marker") {
		t.Fatal("expected only a kubeconfig reference", err)
	}
	r, err := l.Open(ctx)
	if err != nil || r.Health.Target.Container != "api" || r.Health.Status != "Ready" {
		t.Fatal(r.Health, err)
	}
	runner.RunFunc = func(cmd *exec.Cmd) error {
		assertCommand(
			cmd,
			"logs",
			"deployment/api",
			"--container",
			"api",
			"--tail=12",
			"--follow=false",
			"--previous=true",
		)
		return nil
	}
	if err := r.Logs(ctx, 12, false, true); err != nil {
		t.Fatal(err)
	}
	runner.RunFunc = func(cmd *exec.Cmd) error {
		assertCommand(cmd, "get", "events", "--field-selector", "involvedObject.uid=team-uid,type=Warning",
			"--sort-by=.lastTimestamp", "--request-timeout=8s")
		return nil
	}
	if err := r.Events(ctx, true); err != nil {
		t.Fatal(err)
	}
	runner.OutputFunc = func(cmd *exec.Cmd) (string, error) {
		assertCommand(cmd, "top", "pod", "--containers", "--no-headers", "--selector", "app=payments,tier=web",
			"--request-timeout=5s")
		return "", errors.New("forbidden")
	}
	r.Measure(ctx)
	if h := r.Health; h.Metrics != "unavailable" || h.Usage != nil || h.Ready != 2 || h.Status != "Ready" {
		t.Fatal(h)
	}
	runner.OutputFunc = func(*exec.Cmd) (string, error) {
		return "pod-1 api 17m 24Mi\npod-1 sidecar 1m 1Mi\npod-2 api 3m 8Mi", nil
	}
	r.Measure(ctx)
	if h := r.Health; h.Metrics != "available" || h.Usage == nil || h.Usage.CPU != 20 || h.Usage.Memory != 32<<20 {
		t.Fatal(h)
	}
	if err := l.Detach(); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Open(ctx); err == nil || len(runner.OutputCalls()) != 4 || len(runner.RunCalls()) != 2 ||
		os.Getenv("KUBECONFIG") != "unrelated" {
		t.Fatal("unexpected cluster access after detaching", err)
	}
}

func TestOpenRechecksAttachment(t *testing.T) {
	for _, change := range []string{"declaration", "kubeconfig", "uid", "permissions", "checkout"} {
		t.Run(change, func(t *testing.T) {
			response := teamDeployment
			runner := &mocks.MockRunner{OutputFunc: func(*exec.Cmd) (string, error) {
				return response, nil
			}}
			l, opt := fixture(t, runner)
			if _, err := l.Attach(t.Context(), opt); err != nil {
				t.Fatal(err)
			}
			wantCalls := 1
			var err error
			switch change {
			case "declaration":
				modified := strings.ReplaceAll(declaration, "billing", "other")
				err = os.WriteFile(l.w.File, []byte(modified), 0600)
			case "kubeconfig":
				err = os.WriteFile(opt.Kubeconfig, []byte("changed"), 0600)
			case "uid":
				response = strings.ReplaceAll(response, "team-uid", "new-uid")
				wantCalls++
			case "permissions":
				err = os.Chmod(l.path(), 0644)
			case "checkout":
				l.w.State.CheckoutID = "replaced"
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = l.Open(t.Context()); err == nil || len(runner.OutputCalls()) != wantCalls {
				t.Fatal("accepted changed attachment or used an untrusted target", err)
			}
			if err = l.Detach(); err != nil || len(runner.OutputCalls()) != wantCalls {
				t.Fatal("detach depended on remote access", err)
			}
		})
	}
}

func TestSelectContainer(t *testing.T) {
	response := teamDeployment
	runner := &mocks.MockRunner{OutputFunc: func(*exec.Cmd) (string, error) { return response, nil }}
	l, opt := fixture(t, runner)
	missing := strings.ReplaceAll(declaration, ", container: api", "")
	if err := os.WriteFile(l.w.File, []byte(missing), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Attach(t.Context(), opt); err == nil {
		t.Fatal("accepted ambiguous container")
	}
	response = strings.ReplaceAll(response, `,{"name":"sidecar"}`, "")
	h, err := l.Attach(t.Context(), opt)
	if err != nil || h.Target.Container != "api" {
		t.Fatal(h, err)
	}
	response = strings.ReplaceAll(response, `"name":"api"}]`, `"name":"other"}]`)
	if _, err := l.Open(t.Context()); err == nil {
		t.Fatal("followed an unapproved container rename")
	}
}
