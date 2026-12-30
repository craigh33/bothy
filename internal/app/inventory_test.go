package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
)

func savedWorkspace(t *testing.T, home, env string) workspace.Workspace {
	t.Helper()
	w := workspace.Workspace{Home: home, File: filepath.Join(home, "bothy.yaml")}
	if _, err := w.Open(env, "", false); err != nil {
		t.Fatal(err)
	}
	w.State = workspace.State{
		Name: "shop", Environment: env, Path: w.File, Namespace: w.Namespace,
		Phase: "stopped", Cluster: "bothy-test", Runtime: "kind",
	}
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestWorkspaces(t *testing.T) {
	home := t.TempDir()
	savedWorkspace(t, home, "test")
	savedWorkspace(t, home, "preview")
	w := savedWorkspace(t, home, "sources")
	if err := store.Save(w.StatePath, workspace.State{Sources: map[string]string{"api": "local"}}); err != nil {
		t.Fatal(err)
	}
	states, incomplete, err := Workspaces(home)
	if err != nil || incomplete || len(states) != 2 || states[0].Environment != "preview" ||
		states[1].Environment != "test" {
		t.Fatal(states, incomplete, err)
	}
	stale := savedWorkspace(t, home, "stale")
	stale.State.Path += ".moved"
	if err = store.Save(stale.StatePath, stale.State); err != nil {
		t.Fatal(err)
	}
	broken := savedWorkspace(t, home, "broken")
	if err = os.WriteFile(broken.StatePath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	states, incomplete, err = Workspaces(home)
	if err != nil || !incomplete || len(states) != 2 {
		t.Fatal(states, incomplete, err)
	}
}

func TestOpen(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "preview")
	choice := workspace.Workspace{Home: w.Home, File: w.File, State: w.State}
	w.State.Phase = "running"
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	got, err := Open(choice)
	if err != nil || got.State.Phase != "running" || got.Context != "kind-bothy-test" || got.Owner != w.Owner {
		t.Fatal(got.State, err)
	}
	if choice.Owner != "" || choice.State.Phase != "stopped" {
		t.Fatal("opening a workspace mutated the caller")
	}
	choice.State.Environment = "other"
	if _, err = Open(choice); err == nil {
		t.Fatal("accepted a picker namespace with a different environment")
	}
	dir := filepath.Join(w.Home, "stacks", workspace.ID(choice.File, "other"))
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("created a directory for the wrong workspace")
	}
}

func TestOpenStale(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*workspace.State)
	}{
		{"namespace", func(s *workspace.State) { s.Namespace = "bothy-other" }},
		{"file", func(s *workspace.State) { s.Path += ".moved" }},
		{"cluster", func(s *workspace.State) { s.Cluster = "../other" }},
		{"missing runtime", func(s *workspace.State) { s.Runtime = "" }},
		{"missing context", func(s *workspace.State) { s.Runtime = "kubeconfig" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := savedWorkspace(t, t.TempDir(), "test")
			state := w.State
			tc.edit(&state)
			if err := store.Save(w.StatePath, state); err != nil {
				t.Fatal(err)
			}
			if _, err := Open(w); err == nil {
				t.Fatal("accepted invalid saved state")
			}
		})
	}
}
