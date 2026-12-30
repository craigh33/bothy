package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/helm"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/tests/mocks"
)

type downCase struct {
	name      string
	owner     string
	deleteErr error
	wantPhase string
}

func TestDown(t *testing.T) {
	failed := errors.New("delete failed")
	for _, tc := range []downCase{
		{"foreign workspace", "another", nil, phaseRunning},
		{"delete fails", "demo", failed, phaseRunning},
		{"stopped", "demo", nil, "stopped"},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc downCase) run(t *testing.T) {
	t.Helper()
	w := Workspace{
		StatePath: filepath.Join(t.TempDir(), "state.json"),
		State:     State{Phase: phaseRunning, HTTP: map[string]int{"api": 8080}},
	}
	w.Owner, w.Namespace, w.Context = "demo", "bothy-demo", "kind-dev"
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	commands := &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			if cmd.Args[1] == "config" {
				return `{"contexts":[{"name":"kind-dev","context":{"cluster":"kind-dev"}}]}`, nil
			}
			return tc.owner, nil
		},
		RunFunc: func(cmd *exec.Cmd) error {
			const want = "kubectl --context kind-dev -n bothy-demo delete deployment,daemonset,job,service -l bothy.dev/workspace=demo --ignore-not-found --wait=true"
			if strings.Join(cmd.Args, " ") != want {
				t.Fatalf("unexpected deletion %q", cmd.Args)
			}
			return tc.deleteErr
		},
	}
	w.Commands = commands
	err := w.Operate("down", nil)
	if (err == nil) != (tc.wantPhase == "stopped") || tc.deleteErr != nil && !errors.Is(err, tc.deleteErr) {
		t.Fatalf("down = %v", err)
	}
	if tc.owner != "demo" && len(commands.RunCalls()) != 0 {
		t.Fatal("deleted unowned resources")
	}
	data, err := os.ReadFile(w.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	var saved State
	if err = json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Phase != tc.wantPhase || (saved.HTTP == nil) != (tc.wantPhase == "stopped") {
		t.Fatalf("saved state %s", data)
	}
}

func TestRestart(t *testing.T) {
	owned := func(cmd *exec.Cmd) (string, error) {
		if cmd.Args[1] == "config" {
			return `{"contexts":[{"name":"kind-dev","context":{"cluster":"kind-dev"}}]}`, nil
		}
		return "demo", nil
	}
	failed := errors.New("rollout failed")
	for _, tc := range []struct {
		name, service, resource string
		failAt                  int
	}{
		{"deployment", "web", "web", 0},
		{"helm release", "api", "chart-api", 0},
		{"restart fails", "api", "chart-api", 1},
		{"rollout fails", "api", "chart-api", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := Workspace{State: State{Releases: map[string]helm.Release{"api": {Deployment: "chart-api"}}}}
			w.Context, w.Namespace, w.Owner = "kind-dev", "bothy-demo", "demo"
			prefix := "kubectl --context kind-dev -n bothy-demo rollout "
			want := []string{
				prefix + "restart deployment/" + tc.resource,
				prefix + "status deployment/" + tc.resource + " --timeout=300s",
			}
			count := 0
			w.Commands = &mocks.MockRunner{OutputFunc: owned, RunFunc: func(cmd *exec.Cmd) error {
				if strings.Join(cmd.Args, " ") != want[count] {
					t.Fatalf("unexpected rollout %q", cmd.Args)
				}
				count++
				if count == tc.failAt {
					return failed
				}
				return nil
			}}
			err := w.Operate("restart", []string{tc.service})
			wantCalls, wantErr := len(want), error(nil)
			if tc.failAt > 0 {
				wantCalls, wantErr = tc.failAt, failed
			}
			if !errors.Is(err, wantErr) || count != wantCalls {
				t.Fatalf("restart = %v after %d calls", err, count)
			}
		})
	}
}
