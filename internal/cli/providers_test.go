package cli

import (
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
)

func TestProviderFlags(t *testing.T) {
	var list invocation
	if err := list.parse(actionProviders, []string{"--json"}); err != nil || !list.asJSON {
		t.Fatalf("providers --json: enabled %v, error %v", list.asJSON, err)
	}
	want := cluster.Options{Runtime: "minikube", Context: "demo", Kubeconfig: "team.yaml", Registry: "registry.local"}
	args := []string{
		"--runtime", want.Runtime, "--context", want.Context,
		"--kubeconfig", want.Kubeconfig, "--registry", want.Registry,
	}
	for _, action := range []string{actionUp, actionDev, actionRender, actionDoctor} {
		var cmd invocation
		if err := cmd.parse(action, args); err != nil || cmd.target != want {
			t.Errorf("%s: got %+v, %v", action, cmd.target, err)
		}
	}
}

func TestProviderFlagsInvalid(t *testing.T) {
	for _, arg := range []string{"kind", "--workspace=demo", "--context=team"} {
		if err := new(invocation).parse(actionProviders, []string{arg}); err == nil {
			t.Errorf("providers accepted %s", arg)
		}
	}
	for _, flag := range []string{"--runtime", "--cluster", "--context", "--kubeconfig", "--registry"} {
		if err := new(invocation).parse(actionUp, []string{flag + "="}); err == nil {
			t.Errorf("up accepted empty %s", flag)
		}
		for _, action := range []string{actionStatus, actionDown} {
			if err := new(invocation).parse(action, []string{flag + "=demo"}); err == nil {
				t.Errorf("%s accepted %s", action, flag)
			}
		}
	}
}
