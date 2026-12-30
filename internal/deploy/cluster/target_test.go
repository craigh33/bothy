package cluster

import (
	"slices"
	"testing"
)

func TestKube(t *testing.T) {
	target := Target{Context: "kind-demo", Namespace: "bothy-demo"}
	cmd := target.Kube("exec", "app", "--", "echo", "two words")
	want := []string{"kubectl", "--context", "kind-demo", "-n", "bothy-demo", "exec", "app", "--", "echo", "two words"}
	if !slices.Equal(cmd.Args, want) {
		t.Fatalf("got %q, want %q", cmd.Args, want)
	}
}

func TestNode(t *testing.T) {
	for _, tc := range []struct{ backend, tool string }{{"apple", "container"}, {"kind", "docker"}} {
		target := Target{Backend: tc.backend}
		cmd := target.Node("node-a", "echo", "two words")
		want := []string{tc.tool, "exec", "node-a", "echo", "two words"}
		if !slices.Equal(cmd.Args, want) {
			t.Errorf("got %q, want %q", cmd.Args, want)
		}
	}
}
