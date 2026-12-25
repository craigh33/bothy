package stack

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestPostgresVolume(t *testing.T) {
	failed := errors.New("kubectl failed")
	for _, tc := range []struct {
		name, claim, want  string
		readErr, createErr error
		create             bool
	}{
		{name: "fresh", want: config.Postgres, create: true},
		{name: "legacy", claim: "postgres-data:", want: postgres16Overlay},
		{name: "explicit legacy", claim: "postgres-data:16", want: postgres16Overlay},
		{name: "current", claim: "postgres-data:19", want: config.Postgres},
		{name: "unknown", claim: "postgres-data:18"},
		{name: "invalid response", claim: "wrong-volume:19"},
		{name: "lookup failed", readErr: failed},
		{name: "concurrent creation", create: true, createErr: failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands := &mocks.MockRunner{
				OutputFunc: func(*exec.Cmd) (string, error) { return tc.claim, tc.readErr },
				RunFunc:    func(*exec.Cmd) error { return tc.createErr },
			}
			var s Stack
			s.Commands = commands
			s.Context, s.Namespace = "kind-local", "bothy-test"
			overlay, err := s.postgresVolume()
			if overlay != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("overlay %q, error %v", overlay, err)
			}
			calls := commands.RunCalls()
			if !tc.create && len(calls) != 0 {
				t.Fatal("changed an existing or unreadable claim")
			}
			if tc.create {
				const want = "kubectl --context kind-local -n bothy-test create -f deployments/k8s/overlays/local/postgres/resources/pvc.yaml"
				if len(calls) != 1 || strings.Join(calls[0].Cmd.Args, " ") != want {
					t.Fatalf("unexpected creation %v", calls)
				}
			}
		})
	}
}
