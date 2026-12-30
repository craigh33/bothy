package workspace

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/tests/mocks"
)

type profileCase struct {
	name, web, extra string
	remove           bool
}

func TestReconcileAddons(t *testing.T) {
	for _, tc := range []profileCase{
		{name: "last consumer removed", remove: true},
		{name: "shared", web: "postgres"},
		{name: "explicit", extra: "addons: [postgres]"},
		{name: "transitive", extra: "flags: {welcome: true}"},
		{name: "database setup", extra: "databases: [app]"},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc profileCase) run(t *testing.T) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	const spec = `profiles: {full: ["*"], frontend: [web]}
projects:
  api: {image: nginx, connect: [postgres]}
  web: {image: nginx, connect: [%s]}
`
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	data := fmt.Sprintf(spec, tc.web) + tc.extra
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	w := Workspace{StatePath: filepath.Join(dir, "state.json")}
	w.Root, w.Out, w.Owner, w.Namespace, w.Context = root, dir, "demo", "bothy-demo", "kind-dev"
	var commands []string
	w.Commands = &mocks.MockRunner{RunFunc: func(cmd *exec.Cmd) error {
		commands = append(commands, strings.Join(cmd.Args, " "))
		return nil
	}}
	for _, profile := range []string{"full", "frontend", "full"} {
		cfg, err := config.Read(file, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = cfg.Resolve(config.Options{File: file, Profile: profile}); err != nil {
			t.Fatal(err)
		}
		if err = w.Configure(cfg, true, nil); err != nil {
			t.Fatal(err)
		}
		if err = w.beginLaunch(cfg); err != nil {
			t.Fatal(err)
		}
		if err = w.reconcileAddons(); err != nil {
			t.Fatal(err)
		}
		wantPostgres := profile == "full" || !tc.remove
		if slices.Contains(w.State.Addons, config.Postgres) != wantPostgres {
			t.Fatalf("profile %s has add-ons %v", profile, w.State.Addons)
		}
	}
	var want []string
	if tc.remove {
		want = []string{"kubectl --context kind-dev -n bothy-demo delete deployment,service " +
			"-l bothy.dev/workspace=demo,!bothy.dev/project,app.kubernetes.io/managed-by!=Helm " +
			"--field-selector metadata.name=postgres --ignore-not-found --cascade=foreground"}
	}
	if !slices.Equal(commands, want) {
		t.Fatalf("cleanup commands %v, want %v", commands, want)
	}
}

func TestReconcileAddonRetry(t *testing.T) {
	failed := errors.New("cleanup failed")
	w := Workspace{
		State: State{
			Addons: []string{"ministack", "lgtm", "secrets", "other", "vector", "alloy"},
		},
	}
	w.Owner, w.Namespace = "demo", "bothy-demo"
	w.Plan.Addons = []string{"lgtm"}
	w.Commands = &mocks.MockRunner{RunFunc: func(*exec.Cmd) error { return failed }}
	if err := w.reconcileAddons(); !errors.Is(err, failed) {
		t.Fatalf("cleanup failure = %v", err)
	}
	var removed []string
	w.Commands = &mocks.MockRunner{RunFunc: func(cmd *exec.Cmd) error {
		removed = append(removed, cmd.Args[6]+" "+cmd.Args[10])
		return nil
	}}
	if err := w.reconcileAddons(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(
		removed,
		[]string{"deployment,service metadata.name=ministack", "daemonset metadata.name=vector"},
	) {
		t.Fatalf("retry removed %v", removed)
	}
}

func TestPendingAddons(t *testing.T) {
	st := State{Selected: []string{"postgres", "web"}, Ports: map[string]Binding{
		"postgres:5432": {}, "valkey:6379": {}, "web:8080": {}, "other:8888": {},
	}}
	planned := []string{"postgres", "unleash", "databases", "secrets"}
	if got := st.pendingAddons(planned); !slices.Equal(got, []string{"postgres", "unleash", "valkey"}) {
		t.Fatalf("previous and planned add-ons = %v", got)
	}
	if got := st.pendingAddons(nil); !slices.Equal(got, []string{"valkey"}) {
		t.Fatalf("legacy add-ons = %v", got)
	}
}

func TestReconcileAddonsForeignNamespace(t *testing.T) {
	w := Workspace{State: State{Addons: []string{config.Postgres}}}
	w.Owner, w.Namespace = "demo", "bothy-other"
	commands := &mocks.MockRunner{}
	w.Commands = commands
	if err := w.reconcileAddons(); err == nil || len(commands.RunCalls()) != 0 {
		t.Fatalf("foreign namespace cleanup = %v, calls %v", err, commands.RunCalls())
	}
}
