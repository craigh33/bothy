package skaffold

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestExecute(t *testing.T) {
	file, err := filepath.Abs("../../../examples/team-skaffold/bothy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Preview(file, "catalog")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	opt := cluster.Options{Context: p.Context, Kubeconfig: filepath.Join(dir, "trusted")}
	if err = os.WriteFile(opt.Kubeconfig, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	var label string
	raw := ""
	commands := &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			if !slices.Equal(
				cmd.Args[:8],
				[]string{"kubectl", "--kubeconfig", opt.Kubeconfig, "--context", p.Context, "-n", p.Namespace, "get"},
			) {
				t.Fatal(cmd.Args)
			}
			return raw, nil
		},
		RunFunc: func(cmd *exec.Cmd) error {
			if cmd.Args[1] == "run" {
				label = strings.TrimPrefix(cmd.Args[len(cmd.Args)-1], teamLabel+"=")
			}
			return nil
		},
	}
	launch := func(action string) error {
		return p.Execute(t.Context(), commands, dir, action, opt, Permissions{Hooks: true})
	}
	if p.Execute(t.Context(), commands, dir, "run", opt, Permissions{}) == nil || launch("delete") == nil {
		t.Fatal("unreviewed hooks or unmatched delete")
	}
	wrong := opt
	wrong.Context = "different"
	if p.Execute(t.Context(), commands, dir, "dev", wrong, Permissions{Hooks: true}) == nil ||
		len(commands.OutputCalls()) != 0 {
		t.Fatal("contacted an unintended target")
	}
	if err = launch("run"); err != nil || label == "" {
		t.Fatal(err)
	}
	if launch("dev") == nil || launch("run") == nil {
		t.Fatal("duplicate target")
	}
	raw = `{"kind":"Deployment","metadata":{"labels":{"bothy.dev/skaffold-run":"foreign"}}}`
	if launch("delete") == nil {
		t.Fatal("deleted a replacement")
	}
	raw = fmt.Sprintf(`{"kind":"List","items":[{"metadata":{"labels":{"bothy.dev/skaffold-run":%q}}}]}`, label)
	if err = launch("delete"); err != nil {
		t.Fatal(err)
	}
	if launch("dev") == nil {
		t.Fatal("adopted an existing team deployment")
	}
	raw = ""
	if err = launch("dev"); err != nil || len(commands.RunCalls()) != 3 {
		t.Fatal(err)
	}
}

func TestCommand(t *testing.T) {
	p := Plan{dir: t.TempDir()}
	p.Context = "kind-dev"
	p.Namespace = "team-test"
	p.Profile = "local"
	p.Modules = []string{"web"}
	cmd := p.command(t.Context(), "dev", "/trusted/config", "label", "/reviewed/skaffold.yaml")
	args := strings.Join(cmd.Args, " ")
	if cmd.Dir != p.dir {
		t.Fatal(cmd.Dir)
	}
	for _, flag := range []string{"--module web --profile local", "--kube-context kind-dev --namespace team-test", "--profile-auto-activation=false", "--port-forward=user --cleanup=true", "--filename /reviewed/skaffold.yaml"} {
		if !strings.Contains(args, flag) {
			t.Fatal(args)
		}
	}
}
