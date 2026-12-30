package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/deployments"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestLaunchSelection(t *testing.T) {
	w, _ := launchWorkspace(t)
	const project = `name: shop
projects:
  web: {image: nginx, context: ., build: false}
profiles:
  site: [web]
`
	if err := os.WriteFile(w.File, []byte(project), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.Home, "Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	if err := w.SelectRuntime(cluster.Options{Runtime: "kind"}); err != nil {
		t.Fatal(err)
	}
	r := launchRunner{}
	r.install(t, w)
	var watchIDs []string
	for _, tc := range []struct {
		action string
		opts   config.Options
		watch  bool
	}{
		{"dev", config.Options{Profile: "site", Services: []string{"web"}}, true},
		{"up", config.Options{Profile: "site", Published: true}, false},
		{"dev", config.Options{}, false},
	} {
		if err := w.Launch(tc.action, tc.opts, tc.watch); err != nil {
			t.Fatal(err)
		}
		saved, err := readState(w.StatePath, w.Owner)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Profile != tc.opts.Profile || saved.Published != tc.opts.Published ||
			!slices.Equal(saved.DevServices, tc.opts.Services) || saved.WatchConfig != tc.watch {
			t.Fatalf("unexpected %s selection: %+v", tc.action, saved)
		}
		watchIDs = append(watchIDs, saved.WatchID)
	}
	if watchIDs[0] == "" || watchIDs[1] != "" || watchIDs[2] == "" || watchIDs[0] == watchIDs[2] {
		t.Fatalf("expected a fresh ID for each dev launch, got %q", watchIDs)
	}
	if _, err := os.Stat(w.watchPipe(w.State.WatchID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("watch control pipe survived dev exit: %v", err)
	}
	data, err := os.ReadFile(w.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]json.RawMessage
	if err = json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"profile", "published", "devServices", "watchConfig"} {
		if _, ok := record[name]; ok {
			t.Errorf("unexpected default setting %q", name)
		}
	}
}

func TestLaunchReplacedCheckout(t *testing.T) {
	w, _ := launchWorkspace(t)
	dir := filepath.Join(w.Home, "shop")
	w.File = filepath.Join(dir, "bothy.yaml")
	checkout := func() {
		t.Helper()
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(w.File, []byte("name: shop\nprojects: {web: {image: nginx}}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	checkout()
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	if err := w.SelectRuntime(cluster.Options{Runtime: "kind", Cluster: "other"}); err != nil {
		t.Fatal(err)
	}
	r := launchRunner{}
	r.install(t, w)
	if err := w.Launch("up", config.Options{}, false); err != nil {
		t.Fatal(err)
	}
	if err := w.Operate("down", nil); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(w.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-old"); err != nil {
		t.Fatal(err)
	}
	checkout()
	if _, err = w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	w.Commands = &mocks.MockRunner{}
	for _, action := range []string{"up", "dev"} {
		err = w.Launch(action, config.Options{}, false)
		if err == nil || !strings.Contains(err.Error(), "retained data") {
			t.Fatalf("%s accepted a replacement checkout: %v", action, err)
		}
	}
	if current, err := os.ReadFile(w.StatePath); err != nil || string(current) != string(saved) {
		t.Fatalf("original workspace changed: %v", err)
	}
	if _, err = w.Open("review", "", false); err != nil {
		t.Fatal(err)
	}
	if err = w.CheckCheckout(); err != nil {
		t.Fatal(err)
	}
}

func TestLaunchWatchReady(t *testing.T) {
	w, _ := launchWorkspace(t)
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	if err := w.SelectRuntime(cluster.Options{Runtime: "kind"}); err != nil {
		t.Fatal(err)
	}
	r := launchRunner{}
	r.install(t, w)
	for _, watch := range []bool{false, true} {
		ready := make(chan struct{})
		w.WatchReady = func() { close(ready) }
		w.Commands = &mocks.MockRunner{
			OutputFunc: w.Commands.Output,
			RunFunc:    w.Commands.Run,
			RunStartedFunc: func(cmd *exec.Cmd, started func()) error {
				if cmd.Args[0] == "skaffold" && cmd.Args[1] == actionDev {
					started()
					select {
					case <-ready:
					case <-time.After(time.Second):
						return errors.New("dev started without readiness notification")
					}
				}
				return nil
			},
		}
		if err := w.Launch(actionDev, config.Options{}, watch); err != nil {
			t.Fatal(err)
		}
		if w.WatchReady != nil {
			t.Fatal("readiness notification still armed after dev start")
		}
	}
}

func TestLaunchRecovery(t *testing.T) {
	for _, tc := range []launchCase{
		{"failed up", "up", true, phaseFailed},
		{"failed watch", "dev", true, phaseFailed},
		{"completed watch", "dev", false, phaseWatchEnded},
	} {
		t.Run(tc.name, tc.run)
	}
}

type launchCase struct {
	name, action string
	fail         bool
	phase        string
}

func launchWorkspace(t *testing.T) (*Workspace, config.Config) {
	t.Helper()
	home := t.TempDir()
	root, err := deployments.Install(home)
	if err != nil {
		t.Fatal(err)
	}
	// Bind sets tool environment variables for hooks in this process.
	for key := range strings.FieldsSeq("BOTHY_CLUSTER_ID BOTHY_IMAGE_MODE BOTHY_CLUSTER_DIR KUBECONFIG EXPECTED_K8S_CONTEXT SELECTED_CLUSTER_NAME KIND_CLUSTER_NAME BOTHY_WORKSPACE BOTHY_CLUSTER BOTHY_IMAGE_BACKEND BOTHY_LOCAL_REGISTRY K8S_NAMESPACE BOTHY_ROOT DEV_SELECTION") {
		t.Setenv(key, os.Getenv(key))
	}
	t.Setenv("PATH", home)
	for _, tool := range []string{"kubectl", "kustomize", "skaffold", "docker", "kind"} {
		if err = os.WriteFile(filepath.Join(home, tool), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	w := Workspace{Home: home, File: filepath.Join(home, "bothy.yaml")}
	w.Root = root
	if err = os.WriteFile(w.File, []byte("name: shop\nprojects: {web: {image: nginx}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Read(w.File, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Resolve(config.Options{File: w.File}); err != nil {
		t.Fatal(err)
	}
	return &w, c
}

type launchRunner struct {
	failAt  string
	failed  error
	deleted []string
}

func (r *launchRunner) install(t *testing.T, w *Workspace) {
	t.Helper()
	w.Commands = &mocks.MockRunner{
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			switch {
			case cmd.Args[0] == "docker":
				return "", nil
			case cmd.Args[0] == "kind":
				return "bothy-local bothy-other", nil
			case cmd.Args[1] == "config":
				return fmt.Sprintf(`{"contexts":[{"name":%q,"context":{"cluster":%q}}]}`, w.Context, w.Context), nil
			case slices.Contains(cmd.Args, "namespace"):
				return w.Owner, nil
			}
			t.Fatalf("unexpected query %v", cmd.Args)
			return "", nil
		},
		RunStartedFunc: func(cmd *exec.Cmd, started func()) error {
			if cmd.Args[0] == r.failAt {
				return r.failed
			}
			started()
			return nil
		},
		RunFunc: func(cmd *exec.Cmd) error {
			if slices.Contains(cmd.Args, "delete") {
				r.deleted = append(r.deleted, cmd.Args[2])
				if r.failAt == "delete" {
					return r.failed
				}
			}
			if cmd.Args[0] == r.failAt {
				return r.failed
			}
			return nil
		},
	}
}

func (tc launchCase) run(t *testing.T) {
	t.Helper()
	w, c := launchWorkspace(t)
	r := launchRunner{failed: errors.New("command failed")}
	r.install(t, w)
	var err error
	launch := func(action, backend, clusterName string) error {
		if _, err := w.Open("", "", false); err != nil {
			t.Fatal(err)
		}
		if err := w.SelectRuntime(cluster.Options{Runtime: backend, Cluster: clusterName}); err != nil {
			t.Fatal(err)
		}
		return w.launchOnce(context.Background(), action, c, nil)
	}
	r.failAt = "kind"
	if err = launch("up", "kind", "other"); !errors.Is(err, r.failed) || w.State.needsCleanup() {
		t.Fatalf("unconfirmed target %v: %v", w.State, err)
	}
	r.failAt = ""
	if err = launch("up", "kind", ""); err != nil {
		t.Fatal(err)
	}
	if tc.fail {
		r.failAt = "skaffold"
	}
	if err = launch(
		tc.action,
		"kind",
		"",
	); errors.Is(err, r.failed) != tc.fail || w.State.Phase != tc.phase ||
		len(w.State.Ports) != 0 {
		t.Fatalf("relaunch: %v, %v", w.State, err)
	}
	for _, target := range []struct{ backend, cluster string }{{"kind", "other"}, {"apple", ""}} {
		if err = launch(
			"up",
			target.backend,
			target.cluster,
		); err == nil ||
			!strings.Contains(err.Error(), "bothy down") {
			t.Fatalf("allowed target switch: %v", err)
		}
	}
	r.cleanup(t, w)
	if err = launch("up", "kind", "other"); err != nil || w.State.Cluster != "bothy-other" {
		t.Fatalf("switch after cleanup: %v, %v", w.State, err)
	}
}

func (r *launchRunner) cleanup(t *testing.T, w *Workspace) {
	t.Helper()
	var err error
	for _, step := range []string{"delete", ""} {
		if _, err = w.Open("", "", false); err != nil {
			t.Fatal(err)
		}
		if w.State.Cluster != "bothy-local" || w.State.Runtime != "kind" || !w.State.needsCleanup() {
			t.Fatalf("lost target %v", w.State)
		}
		if err = w.SelectRuntime(cluster.Options{}); err != nil {
			t.Fatal(err)
		}
		if err = w.Bind(); err != nil {
			t.Fatal(err)
		}
		r.failAt = step
		if err = w.Operate("down", nil); errors.Is(err, r.failed) != (step != "") {
			t.Fatalf("down: %v", err)
		}
	}
	if !slices.Equal(r.deleted, []string{"kind-bothy-local", "kind-bothy-local"}) {
		t.Fatalf("cleanup targets %v", r.deleted)
	}
}

func TestLegacyCleanup(t *testing.T) {
	for _, phase := range []string{phaseFailed, phaseWatchEnded, phaseStarting, phaseRunning, phaseWatching, "stopped"} {
		st := State{Phase: phase, Selected: []string{"web"}}
		if st.needsCleanup() != (phase != "stopped") {
			t.Errorf("incorrect cleanup guard for %s", phase)
		}
	}
}

func TestLaunchApproval(t *testing.T) {
	w, cfg := launchWorkspace(t)
	w.Commands = &mocks.MockRunner{}
	if _, err := w.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	if err := w.SelectRuntime(cluster.Options{Runtime: "kind"}); err != nil {
		t.Fatal(err)
	}
	denied := errors.New("approval withdrawn")
	w.Approval = func() error { return denied }
	for name, run := range map[string]func() error{
		"launch":    func() error { return w.Launch("up", config.Options{}, false) },
		"configure": func() error { return w.configurePorts(cfg, true) },
		"save":      func() error { return w.beginLaunch(cfg) },
		"resources": func() error { return w.reconcile(cfg) },
		"build":     func() error { return w.deploy(t.Context(), "up", nil) },
		"forward":   func() error { return w.forward(nil) },
		"restart":   func() error { return w.Operate("restart", []string{"web"}) },
		"down":      func() error { return w.Operate("down", nil) },
	} {
		t.Run(name, func(t *testing.T) {
			if err := run(); !errors.Is(err, denied) {
				t.Fatal("side effect before approval", err)
			}
		})
	}
	if _, err := os.Stat(w.StatePath); !os.IsNotExist(err) {
		t.Fatal("unapproved command saved state")
	}
	w.Approval = func() error { return nil }
	for _, watch := range []bool{false, true} {
		if err := w.Launch(actionDev, config.Options{}, watch); err == nil {
			t.Fatal("agent started unattended development session")
		}
	}
	runner := launchRunner{}
	runner.install(t, w)
	if err := w.Launch("up", config.Options{}, false); err != nil {
		t.Fatal(err)
	}
}
