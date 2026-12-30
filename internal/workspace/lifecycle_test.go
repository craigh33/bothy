package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/tests/mocks"
)

func lifecycleWorkspace(t *testing.T) (*Workspace, *launchRunner) {
	t.Helper()
	w, _ := launchWorkspace(t)
	file, err := filepath.EvalSymlinks(w.File)
	if err != nil {
		t.Fatal(err)
	}
	w.File = file
	if _, err = w.Open("preview", "", false); err != nil {
		t.Fatal(err)
	}
	w.State = State{
		Environment: "preview", Path: file, Namespace: w.Namespace,
		Name: "shop", Runtime: "kind", Cluster: "bothy-other", Phase: phaseRunning,
		Profile: "site", Published: true,
	}
	const spec = "profiles: {site: [web]}\nprojects: {web: {image: nginx}, api: {image: nginx}}\n"
	if err = os.WriteFile(file, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	if err = store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	runner := &launchRunner{failed: errors.New("stop failed")}
	runner.install(t, w)
	return w, runner
}

func TestApplyLaunch(t *testing.T) {
	const spec = `profiles: {site: [web]}
projects:
  api: {image: nginx, context: .}
  web: {image: nginx, context: .}
`
	for _, tc := range []struct {
		name, action     string
		launch           LaunchOptions
		selected, builds []string
	}{
		{"up", Start, LaunchOptions{}, []string{"api", "web"}, []string{"web"}},
		{"published", Start, LaunchOptions{Profile: "site", Published: true}, []string{"web"}, nil},
		{"watch", Develop, LaunchOptions{WatchConfig: true, Published: true}, []string{"api", "web"}, nil},
		{"dev", Develop, LaunchOptions{Profile: "site", Services: []string{"api"}}, []string{"api", "web"}, []string{"api"}},
	} {
		w, _ := lifecycleWorkspace(t)
		if err := os.WriteFile(w.File, []byte(spec), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.Home, "Dockerfile"), []byte("FROM scratch\n"), 0600); err != nil {
			t.Fatal(err)
		}
		w.State.Sources = map[string]string{"api": "published", "web": "local"}
		if err := store.Save(w.StatePath, w.State); err != nil {
			t.Fatal(err)
		}
		if len(tc.launch.Services) > 0 {
			if err := w.SetServices([]string{"api"}, "disable"); err != nil {
				t.Fatal(err)
			}
		}
		change := Transition{
			File:      w.File,
			Namespace: w.Namespace,
			State:     w.State,
			Action:    tc.action,
			Launch:    &tc.launch,
		}
		if err := w.Apply(t.Context(), change); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		saved, err := readState(w.StatePath, w.Owner)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(saved.Selected)
		if saved.Profile != tc.launch.Profile || saved.Published != tc.launch.Published ||
			saved.WatchConfig != tc.launch.WatchConfig || !slices.Equal(saved.DevServices, tc.launch.Services) ||
			!slices.Equal(saved.Selected, tc.selected) || !slices.Equal(saved.Builds, tc.builds) ||
			saved.Cluster != "bothy-other" || (saved.Phase == phaseRunning) != (tc.action == Start) {
			t.Fatalf("unexpected %s launch: %+v", tc.name, saved)
		}
	}
}

func TestApplyNewWorkspace(t *testing.T) {
	w, _ := lifecycleWorkspace(t)
	lock, err := w.Open("qa", "", true)
	if err != nil {
		t.Fatal(err)
	}
	change := Transition{
		File: w.File, Namespace: w.Namespace, Action: Start, State: w.State,
		Launch: &LaunchOptions{Target: cluster.Options{Runtime: "kind", Cluster: "development"}},
	}
	err = w.Apply(t.Context(), change)
	if closeErr := lock.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err == nil || !strings.Contains(err.Error(), "stop the current") {
		t.Fatal(err)
	}
	if err = w.Apply(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	if w.State.Cluster != "bothy-development" || w.State.Environment != "qa" || w.State.Phase != phaseRunning {
		t.Fatal(w.State)
	}
	if err = w.Apply(t.Context(), change); err == nil || !strings.Contains(err.Error(), "workspace changed") {
		t.Fatal(err)
	}
	change.State.Environment = "invalid/name"
	if err = w.Apply(t.Context(), change); err == nil || !strings.Contains(err.Error(), "environment name") {
		t.Fatal(err)
	}
}

func TestApplyLaunchGuards(t *testing.T) {
	for _, tc := range []struct {
		name, action, phase string
		launch              *LaunchOptions
		want                string
	}{
		{"no dev options", Develop, phaseRunning, nil, "reopen"},
		{"implicit start", Start, phaseRunning, nil, "reopen"},
		{"dev in progress", Start, phaseWatching, &LaunchOptions{}, "stop the current"},
		{"second dev", Develop, phaseWatching, &LaunchOptions{}, "stop the current"},
		{"starting", Develop, phaseStarting, &LaunchOptions{}, "stop the current"},
		{"stop", Stop, phaseRunning, &LaunchOptions{}, "only up and dev"},
		{"restart", Restart, phaseRunning, &LaunchOptions{}, "only up and dev"},
		{"watch", Watch, phaseRunning, &LaunchOptions{}, "only up and dev"},
		{"unwatch", Unwatch, phaseWatching, &LaunchOptions{}, "only up and dev"},
		{"watch on up", Start, phaseRunning, &LaunchOptions{WatchConfig: true}, "require bothy dev"},
		{"service on up", Start, phaseRunning, &LaunchOptions{Services: []string{"api"}}, "require bothy dev"},
		{"published service", Develop, phaseRunning, &LaunchOptions{Services: []string{"web"}, Published: true}, "choose local"},
		{"unknown service", Develop, phaseRunning, &LaunchOptions{Services: []string{"missing"}}, "unknown service"},
		{"unknown profile", Start, phaseRunning, &LaunchOptions{Profile: "missing"}, "unknown profile"},
		{"target change", Start, phaseRunning, &LaunchOptions{Target: cluster.Options{Cluster: "new"}}, "bothy down"},
		{"context change", Develop, phaseRunning, &LaunchOptions{Target: cluster.Options{Context: "new"}}, "bothy down"},
		{"registry on kind", Start, phaseRunning, &LaunchOptions{Target: cluster.Options{Registry: "registry.test"}}, "existing Kubernetes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, r := lifecycleWorkspace(t)
			w.State.Phase = tc.phase
			if err := store.Save(w.StatePath, w.State); err != nil {
				t.Fatal(err)
			}
			change := Transition{
				Action:    tc.action,
				State:     w.State,
				File:      w.File,
				Namespace: w.Namespace,
				Launch:    tc.launch,
			}
			err := w.Apply(t.Context(), change)
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(r.deleted) > 0 ||
				w.State.Phase != tc.phase {
				t.Fatal(err, r.deleted, w.State.Phase)
			}
		})
	}
}

func TestApplyLaunchRegistry(t *testing.T) {
	for _, key := range []string{
		"HELM_KUBEAPISERVER", "HELM_KUBECONTEXT", "SKAFFOLD_KUBECONFIG",
		"SKAFFOLD_KUBE_CONTEXT", "SKAFFOLD_DEFAULT_REPO", "SKAFFOLD_PUSH",
	} {
		t.Setenv(key, "")
	}
	w, _ := lifecycleWorkspace(t)
	w.State.Phase = "stopped"
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	previous := w.Commands
	w.Commands = &mocks.MockRunner{
		RunFunc: previous.Run,
		OutputFunc: func(cmd *exec.Cmd) (string, error) {
			if cmd.Args[1] == "config" {
				return `{"current-context":"team","clusters":[{"name":"test","cluster":{"server":"https://test.invalid"}}]}`, nil
			}
			return previous.Output(cmd)
		},
	}
	const registry = "registry.test/demo"
	target := cluster.Options{
		Runtime:    cluster.Existing,
		Context:    "team",
		Kubeconfig: filepath.Join(w.Home, "test.yaml"),
		Registry:   registry,
	}
	change := Transition{
		File: w.File, State: w.State, Namespace: w.Namespace, Action: Start, Launch: &LaunchOptions{Target: target},
	}
	if err := w.Apply(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	if w.Registry != registry || w.ImageMode != cluster.ImageRegistry || w.State.Kubeconfig != target.Kubeconfig ||
		w.State.Cluster != target.Context || w.State.Runtime != cluster.Existing {
		t.Fatalf("unexpected target: %+v", w.State)
	}
	data, err := os.ReadFile(w.StatePath)
	if err != nil || strings.Contains(string(data), registry) {
		t.Fatal("saved a registry", err)
	}
	change.State, change.Launch = w.State, &LaunchOptions{}
	if err := w.Apply(t.Context(), change); err != nil || w.Registry != "" || w.ImageMode != "" {
		t.Fatalf("unexpected registry reuse: %q %q %v", w.Registry, w.ImageMode, err)
	}
}

func TestApply(t *testing.T) {
	w, r := lifecycleWorkspace(t)
	for _, action := range []string{Restart, Stop, Start, Watch} {
		change := Transition{Action: action, State: w.State, File: w.File, Namespace: w.Namespace}
		if err := w.Apply(t.Context(), change); err != nil {
			t.Fatal(action, err)
		}
		saved, err := readState(w.StatePath, w.Owner)
		if err != nil {
			t.Fatal(err)
		}
		if saved.Environment != "preview" || saved.Profile != "site" || !saved.Published ||
			saved.Cluster != "bothy-other" ||
			!slices.Equal(saved.Selected, []string{"web"}) {
			t.Fatalf("%s lost its launch selection: %+v", action, saved)
		}
		want := map[string]string{Start: phaseRunning, Restart: phaseRunning, Stop: "stopped", Watch: phaseWatchEnded}
		if saved.Phase != want[action] || saved.WatchConfig != (action == Watch) {
			t.Fatalf("%s: %+v", action, saved)
		}
	}
	if !slices.Equal(r.deleted, []string{"kind-bothy-other", "kind-bothy-other", "-m"}) {
		t.Fatalf("deleted %v", r.deleted)
	}
}

func TestApplyRestart(t *testing.T) {
	for _, tc := range []struct{ name, project string }{
		{"syntax", "projects: ["},
		{"profile", "projects: {web: {image: nginx}}"},
		{"selection", "profiles: {site: [web]}\nprojects: {web: {image: nginx}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, r := lifecycleWorkspace(t)
			if err := os.WriteFile(w.File, []byte(tc.project), 0600); err != nil {
				t.Fatal(err)
			}
			if err := w.SetServices([]string{"web"}, "disable"); err != nil {
				t.Fatal(err)
			}
			err := w.Apply(
				t.Context(),
				Transition{Action: Restart, State: w.State, File: w.File, Namespace: w.Namespace},
			)
			if err == nil || len(r.deleted) != 0 || w.State.Phase != phaseRunning {
				t.Fatal(err, r.deleted, w.State.Phase)
			}
		})
	}
	w, r := lifecycleWorkspace(t)
	r.failAt = "delete"
	err := w.Apply(t.Context(), Transition{Action: Restart, State: w.State, File: w.File, Namespace: w.Namespace})
	if !errors.Is(err, r.failed) || w.State.Phase != phaseRunning {
		t.Fatal(err, w.State.Phase)
	}
}

func TestApplyStale(t *testing.T) {
	w, r := lifecycleWorkspace(t)
	change := Transition{Action: Stop, State: w.State, File: w.File, Namespace: w.Namespace}
	change.State.ApprovalID = "replacement"
	if err := w.Apply(t.Context(), change); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	change.State = w.State
	change.State.Cluster = "bothy-different"
	if err := w.Apply(t.Context(), change); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	change.State = w.State
	change.Namespace = "bothy-different"
	if err := w.Apply(t.Context(), change); err == nil || !strings.Contains(err.Error(), "identity") {
		t.Fatal(err)
	}
	if len(r.deleted) != 0 {
		t.Fatal(r.deleted)
	}
}

func TestApplyReviewID(t *testing.T) {
	for _, which := range []string{"override", "switch", "source"} {
		t.Run(which, func(t *testing.T) {
			w, r := lifecycleWorkspace(t)
			change := Transition{
				File:      w.File,
				Namespace: w.Namespace,
				State:     w.State,
				Action:    Restart,
				ReviewID:  w.ReviewID(),
			}
			if change.ReviewID == "" {
				t.Fatal("missing review ID")
			}
			var saveErr error
			switch which {
			case "override":
				saveErr = os.WriteFile(
					filepath.Join(filepath.Dir(w.File), "bothy.local.yaml"),
					[]byte("name: changed"),
					0600,
				)
			case "switch":
				saveErr = os.WriteFile(filepath.Join(w.DataDir, ServicesFile), []byte("web: false"), 0600)
			case "source":
				w.State.Sources = map[string]string{"web": "published"}
				saveErr = store.Save(w.StatePath, w.State)
			}
			if saveErr != nil {
				t.Fatal(saveErr)
			}
			err := w.Apply(t.Context(), change)
			if err == nil || !strings.Contains(err.Error(), "review the action again") || len(r.deleted) > 0 {
				t.Fatal(err, r.deleted)
			}
		})
	}
}

func TestApplyChangeDuringRestart(t *testing.T) {
	w, r := lifecycleWorkspace(t)
	change := Transition{File: w.File, Namespace: w.Namespace, State: w.State, Action: Restart, ReviewID: w.ReviewID()}
	query := w.Commands.Output
	w.Commands = &mocks.MockRunner{
		RunFunc: w.Commands.Run,
		OutputFunc: func(c *exec.Cmd) (string, error) {
			if slices.Contains(c.Args, "namespace") {
				if err := os.WriteFile(
					filepath.Join(w.DataDir, ServicesFile),
					[]byte(`{"api":false}`),
					0600,
				); err != nil {
					t.Fatal(err)
				}
			}
			return query(c)
		},
	}
	err := w.Apply(t.Context(), change)
	if err == nil || !strings.Contains(err.Error(), "review the action again") || len(r.deleted) != 0 {
		t.Fatalf("restart acted on an edit during verification: err %v, deletes %v", err, r.deleted)
	}
}

func TestReviewIDStateAlias(t *testing.T) {
	w, _ := lifecycleWorkspace(t)
	before := w.ReviewID()
	alias := filepath.Join(t.TempDir(), "state")
	if err := os.Symlink(w.DataDir, alias); err != nil {
		t.Fatal(err)
	}
	w.DataDir = alias
	if before != w.ReviewID() {
		t.Fatal("a missing optional file changed the review across aliases")
	}
}
