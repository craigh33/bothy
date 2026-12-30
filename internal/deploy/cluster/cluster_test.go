package cluster

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/tests/mocks"
)

const localContexts = `{"contexts":[{"name":"other","context":{"cluster":"shared"}},{"name":"kind-dev","context":{"cluster":"kind-dev"}}]}`

func TestVerify(t *testing.T) {
	failure := errors.New("kubectl unavailable")
	for _, tc := range []struct {
		name, contexts, owner, label string
		configErr, labelErr          error
		want                         string
	}{
		{name: "owned", contexts: localContexts, owner: "dev", label: "dev"},
		{name: "missing", contexts: `{}`, want: "cannot verify"},
		{name: "foreign", contexts: `{"contexts":[{"name":"kind-dev","context":{"cluster":"shared"}}]}`, want: "cannot verify"},
		{name: "config failure", configErr: failure, want: failure.Error()},
		{name: "invalid config", contexts: "{", want: "unexpected end"},
		{name: "missing label", contexts: localContexts, owner: "dev", want: "unowned"},
		{name: "foreign label", contexts: localContexts, owner: "dev", label: "shared", want: "unowned"},
		{name: "empty owner", contexts: localContexts, want: "unowned"},
		{name: "lookup failure", contexts: localContexts, owner: "dev", labelErr: failure, want: failure.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				switch strings.Join(cmd.Args, " ") {
				case "kubectl config view -o json":
					return tc.contexts, tc.configErr
				case `kubectl --context kind-dev -n bothy-dev get namespace bothy-dev -o jsonpath={.metadata.labels.bothy\.dev/workspace}{.metadata.labels.bothy\.dev/run}`:
					if tc.contexts != localContexts {
						t.Fatal("queried an unverified context")
					}
					return tc.label, tc.labelErr
				default:
					t.Fatalf("unexpected command %q", cmd.Args)
					return "", nil
				}
			}}
			target := Target{Commands: commands, Context: "kind-dev", Namespace: "bothy-dev", Owner: tc.owner}
			err := target.Verify()
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("Verify() = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestSetupKind(t *testing.T) {
	t.Setenv("KIND_CONFIG", "demo.yaml")
	t.Setenv("KUBECONFIG", "local.yaml")
	for _, tc := range []struct {
		name, clusters, want string
	}{
		{"create", "dev-two", "kind create cluster --config demo.yaml --name dev --kubeconfig local.yaml"},
		{"reuse", "other\ndev", "kind export kubeconfig --name dev --kubeconfig local.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands := &mocks.MockRunner{
				OutputFunc: func(cmd *exec.Cmd) (string, error) {
					switch strings.Join(cmd.Args, " ") {
					case "kubectl config view -o json":
						return localContexts, nil
					case "kind get clusters":
						return tc.clusters, nil
					default:
						t.Fatalf("unexpected %q", cmd.Args)
						return "", nil
					}
				},
				RunFunc: func(*exec.Cmd) error { return nil },
			}
			target := Target{
				Commands: commands,
				Backend:  backendKind,
				Cluster:  "dev",
				Context:  "kind-dev",
				Owner:    "dev",
			}
			if err := target.Setup(); err != nil {
				t.Fatal(err)
			}
			calls := commands.RunCalls()
			if len(calls) != 1 || strings.Join(calls[0].Cmd.Args, " ") != tc.want {
				t.Fatalf("unexpected setup commands %v", calls)
			}
		})
	}
}

func TestDelete(t *testing.T) {
	for _, tc := range []struct {
		name, backend, context, clusters, want string
		refuse                                 bool
	}{
		{"foreign kind", backendKind, "other", "", "", true},
		{"kind", backendKind, "kind-dev", "", "kind delete cluster --name dev", false},
		{"missing apple", backendApple, "dev", "other", "", false},
		{"apple", backendApple, "dev", "dev", "container cluster delete --name dev", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands := &mocks.MockRunner{OutputFunc: func(cmd *exec.Cmd) (string, error) {
				if cmd.Args[0] == "kubectl" {
					return localContexts, nil
				}
				return tc.clusters, nil
			}, RunFunc: func(*exec.Cmd) error { return nil }}
			target := Target{Commands: commands, Backend: tc.backend, Cluster: "dev", Context: tc.context}
			if err := target.Delete(); (err != nil) != tc.refuse {
				t.Fatalf("Delete() = %v", err)
			}
			calls := commands.RunCalls()
			if tc.want == "" {
				if len(calls) != 0 {
					t.Fatal("unexpected deletion")
				}
				return
			}
			if len(calls) != 1 || strings.Join(calls[0].Cmd.Args, " ") != tc.want {
				t.Fatalf("unexpected delete commands %v", calls)
			}
		})
	}
}

func TestDeleteIsolatesForeignContext(t *testing.T) {
	commands := &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			if cmd.Args[0] == "kubectl" {
				return localContexts, nil
			}
			return "dev", nil
		},
		RunFunc: func(*exec.Cmd) error { return nil },
	}
	target := Target{Commands: commands, Backend: backendApple, Cluster: "dev", Context: "other"}
	if err := target.Delete(); err != nil {
		t.Fatal(err)
	}
	calls := commands.RunCalls()
	if len(calls) != 1 || !slices.ContainsFunc(calls[0].Cmd.Env, func(s string) bool {
		return strings.HasPrefix(s, "KUBECONFIG=") && strings.Contains(s, "bothy-kubeconfig-")
	}) {
		t.Fatal("missing isolated kubeconfig")
	}
}

func TestReclaim(t *testing.T) {
	for _, tc := range []reclaimCase{
		{"read only", "ro,relatime", "", true, false},
		{"emergency", "rw,emergency_ro", "", true, false},
		{"disabled gc", "rw", "imageMaximumGCAge: 0s\n", false, true},
		{"custom gc", "rw", "imageMaximumGCAge: 8h\n", false, false},
		{"missing gc", "rw", "kind: KubeletConfiguration\n", false, true},
	} {
		t.Run(tc.name, tc.run)
	}
}

type reclaimCase struct {
	name, mount, config string
	repair, update      bool
}

func (tc reclaimCase) run(t *testing.T) {
	t.Helper()
	updated := false
	commands := &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			switch {
			case cmd.Args[1] == "config":
				return localContexts, nil
			case slices.Contains(cmd.Args, "nodes"):
				return "node-a", nil
			case slices.Contains(cmd.Args, "findmnt"):
				return tc.mount, nil
			case slices.Contains(cmd.Args, "tee"):
				buf, err := io.ReadAll(cmd.Stdin)
				if err != nil || !strings.Contains(string(buf), "imageMaximumGCAge: 24h") {
					t.Fatal(string(buf), err)
				}
				updated = true
				return "", nil
			default:
				t.Fatal(cmd.Args)
				return "", nil
			}
		},
		RunFunc: func(cmd *exec.Cmd) error {
			if slices.Contains(cmd.Args, "cat") {
				_, err := io.WriteString(cmd.Stdout, tc.config)
				return err
			}
			if slices.Contains(cmd.Args, "test") {
				return os.ErrNotExist
			}
			return nil
		},
	}
	target := Target{Commands: commands, Backend: backendApple, Context: "kind-dev"}
	err := target.Reclaim()
	if (err != nil) != tc.repair || updated != tc.update {
		t.Fatalf("Reclaim() = %v, updated %t", err, updated)
	}
	if tc.repair && len(commands.RunCalls()) != 0 {
		t.Fatal("modified unhealthy node")
	}
}
