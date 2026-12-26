package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/store"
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
