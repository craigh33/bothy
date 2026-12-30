package cluster

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/tests/mocks"
)

const teamView = `{"apiVersion":"v1","kind":"Config","current-context":"dev/team",
"clusters":[{"name":"shared","cluster":{"server":"https://dev.example.test"}}],
"contexts":[{"name":"dev/team","context":{"cluster":"shared","user":"team"}}],
"users":[{"name":"team","user":{"token":"dummy-for-test"}}]}`

func TestUseContext(t *testing.T) {
	t.Chdir(t.TempDir())
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	separator := string(os.PathListSeparator)
	t.Setenv("KUBECONFIG", "first"+separator+separator+"second")
	target := new(Target)
	if err = target.UseContext(Provider{}, Options{Context: "dev/with a space"}); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(wd, "first") + separator + filepath.Join(wd, "second")
	if target.Context != "dev/with a space" || target.Kubeconfig != want || target.Backend != Existing {
		t.Fatalf("unexpected target %+v", target)
	}
}

func TestInvalidContext(t *testing.T) {
	for _, opt := range []Options{
		{Context: ""}, {Context: " "}, {Context: "-other"}, {Context: "dev\nteam"},
		{Context: "team", Cluster: "managed"}, {Context: "team", Kubeconfig: string(os.PathListSeparator)},
	} {
		if err := new(Target).UseContext(Provider{}, opt); err == nil {
			t.Errorf("accepted %+v", opt)
		}
	}
	if err := new(Target).UseContext(Provider{ImageMode: ImageMinikube}, Options{Context: "../team"}); err == nil {
		t.Error("accepted a path as a Minikube profile")
	}
}

func TestRegistryPrefix(t *testing.T) {
	for _, prefix := range []string{"localhost:5000", "registry.test/dev_a", "registry:443/team/project", "127.0.0.1:5000/demo"} {
		if !validRegistry(prefix) {
			t.Errorf("rejected %s", prefix)
		}
	}
	for _, prefix := range []string{"team/app", "user@registry.test", "https://registry.test", "registry:0", "registry:66666", "example.org/../other", "example.org/team:tag", "registry.test/"} {
		if validRegistry(prefix) {
			t.Errorf("accepted %s", prefix)
		}
	}
}

func TestExistingCluster(t *testing.T) {
	const name = "dev/team"
	file := filepath.Join(t.TempDir(), "config")
	owner := "team"
	view := teamView
	commands := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
		if slices.Equal(cmd.Args, []string{"kubectl", "config", "view", "--minify", "-o", "json", "--context", name}) {
			if !slices.Contains(cmd.Env, "KUBECONFIG="+file) {
				t.Fatal("wrong config")
			}
			return view, nil
		}
		if strings.Join(
			cmd.Args,
			" ",
		) != `kubectl --context dev/team -n bothy-team get namespace bothy-team -o jsonpath={.metadata.labels.bothy\.dev/workspace}{.metadata.labels.bothy\.dev/run}` {
			t.Fatalf("unexpected command %q", cmd.Args)
		}
		return owner, nil
	}}
	target := Target{Commands: commands, Namespace: "bothy-team", Owner: "team"}
	if err := target.UseContext(Provider{}, Options{Context: name, Kubeconfig: file}); err != nil {
		t.Fatal(err)
	}
	if err := target.Setup(); err != nil || target.ClusterID == "" {
		t.Fatalf("Setup: %v", err)
	}
	if err := target.Verify(); err != nil {
		t.Fatal(err)
	}
	owner = "other"
	if err := target.Verify(); err == nil || !strings.Contains(err.Error(), "unowned") {
		t.Fatalf("foreign namespace: %v", err)
	}
	view = strings.Replace(teamView, "dev.example", "other.example", 1)
	if err := target.Setup(); err == nil || !strings.Contains(err.Error(), "another cluster") {
		t.Fatalf("retargeted: %v", err)
	}
	if err := target.Delete(); err == nil {
		t.Error("allowed cluster deletion")
	}
	if _, err := target.Nodes(); err == nil {
		t.Error("allowed node access")
	}
	if len(commands.RunCalls()) != 0 {
		t.Fatal("ran a mutating command")
	}
}

func TestPinContext(t *testing.T) {
	const original = "/tmp/team.yaml"
	t.Setenv("KUBECONFIG", original)
	target := Target{
		Out:        t.TempDir(),
		Context:    "dev/team",
		Kubeconfig: original,
		Owner:      "team",
		Namespace:  "bothy-team",
	}
	target.Commands = &mocks.MockRunner{OutputFunc: func(*exec.Cmd) (string, error) { return teamView, nil }}
	if err := target.CheckContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := target.PinContext(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(target.Out, "context.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "dummy-for-test") || !strings.Contains(string(data), "dev.example.test") {
		t.Fatal("expected cluster without user credentials")
	}
	if target.Kubeconfig != original || os.Getenv("KUBECONFIG") != path+string(os.PathListSeparator)+original {
		t.Fatal("did not retain original kubeconfig")
	}
}
