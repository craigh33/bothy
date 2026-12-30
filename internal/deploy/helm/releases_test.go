package helm

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestReconcile(t *testing.T) {
	current := map[string]Release{"web": {Name: "current"}}
	previous := map[string]Release{"old": {Name: "removed"}, "api": {Name: "current"}, "lost": {Name: "unowned"}}
	failed := errors.New("helm failed")
	for _, tc := range []struct {
		name                         string
		all, owned                   []string
		listErr, ownerErr, removeErr error
		want                         error
		remove                       bool
	}{
		{name: "empty"},
		{name: "list fails", listErr: failed, want: failed},
		{name: "selector fails", all: []string{"removed"}, ownerErr: failed, want: failed},
		{name: "keep another workspace", all: []string{"unowned"}},
		{name: "keep renamed service", all: []string{"current"}, owned: []string{"current"}},
		{name: "only remove obsolete", all: []string{"current", "removed", "unowned"}, owned: []string{"current", "removed"}, remove: true},
		{name: "uninstall fails", all: []string{"removed"}, owned: []string{"removed"}, remove: true, removeErr: failed, want: failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &mocks.MockReleaseStore{
				ListFunc: func(selector string) ([]string, error) {
					switch selector {
					case "":
						return tc.all, tc.listErr
					case "bothy.dev/workspace=demo":
						return tc.owned, tc.ownerErr
					default:
						t.Fatal(selector)
						return nil, nil
					}
				},
				UninstallFunc: func(string) error { return tc.removeErr },
			}
			if err := reconcile(store, "demo", current, previous); !errors.Is(err, tc.want) {
				t.Fatalf("reconcile() = %v, want %v", err, tc.want)
			}
			calls := store.UninstallCalls()
			if tc.remove && (len(calls) != 1 || calls[0].Name != "removed") || !tc.remove && len(calls) != 0 {
				t.Fatalf("uninstall calls %v", calls)
			}
		})
	}
}

func TestReconcileRefusesUnowned(t *testing.T) {
	store := &mocks.MockReleaseStore{ListFunc: func(selector string) ([]string, error) {
		if selector == "" {
			return []string{"reserved", "old"}, nil
		}
		return []string{"old"}, nil
	}}
	err := reconcile(
		store,
		"demo",
		map[string]Release{"api": {Name: "reserved"}},
		map[string]Release{"db": {Name: "old"}},
	)
	if err == nil || !strings.Contains(err.Error(), "unowned Helm release reserved") ||
		len(store.UninstallCalls()) != 0 {
		t.Fatalf("expected ownership check before uninstall, got %v", err)
	}
}

func TestReconcileScope(t *testing.T) {
	previous := map[string]Release{"db": {Name: "data"}}
	commands := &mocks.MockRunner{}
	target := cluster.Target{Commands: commands, Owner: "demo", Context: "kind-dev", Namespace: "default"}
	if err := Reconcile(&target, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := Reconcile(&target, nil, previous); err == nil {
		t.Fatal("allowed shared namespace")
	}
	target.Namespace = "bothy-demo"
	const prefix = "helm --kube-context kind-dev --namespace bothy-demo "
	const list = prefix + "list --short --deployed --failed --pending --uninstalling --max 0"
	commands.OutputFunc = func(*exec.Cmd) (string, error) { return "data\n", nil }
	commands.RunFunc = func(*exec.Cmd) error { return nil }
	if err := Reconcile(&target, nil, previous); err != nil {
		t.Fatal(err)
	}
	got := commands.OutputCalls()
	if len(got) != 2 || strings.Join(got[0].Cmd.Args, " ") != list ||
		strings.Join(got[1].Cmd.Args, " ") != list+" --selector bothy.dev/workspace=demo" {
		t.Fatalf("unexpected list commands %v", got)
	}
	run := commands.RunCalls()
	if len(run) != 1 || strings.Join(run[0].Cmd.Args, " ") != prefix+"uninstall data --wait" {
		t.Fatalf("unexpected uninstall %v", run)
	}
}
