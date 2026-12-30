package library

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

type preferences map[string]string

func (p preferences) String(key string) string    { return p[key] }
func (p preferences) SetString(key, value string) { p[key] = value }
func (p preferences) RemoveValue(key string)      { delete(p, key) }

func TestEntries(t *testing.T) {
	prefs := preferences{}
	home := t.TempDir()
	l := New(home, prefs)
	file := filepath.Join(home, "bothy.yaml")
	w := workspace.Workspace{
		File: file,
		State: workspace.State{
			Name:        "shop",
			Path:        file,
			Environment: "preview",
			Cluster:     "bothy-local",
			WatchID:     "sensitive",
		},
	}
	l.Remember(w)
	saved := []workspace.State{w.State}
	w.State.Environment = "dev"
	l.Remember(w)
	l.Remember(w)
	loaded := New(home, prefs)
	entries := loaded.Entries(saved, "")
	if len(entries) != 2 || entries[0].Environment != "dev" || entries[0].WatchID != "" || entries[0].Cluster != "" ||
		entries[1].Cluster != "bothy-local" {
		t.Fatal(entries)
	}
	if hits := loaded.Entries(saved, " BOTHY-LOCAL "); len(hits) != 1 || hits[0].Environment != "preview" {
		t.Fatal(hits)
	}
	if New(t.TempDir(), prefs).Last().Path != "" {
		t.Fatal("unexpected cross-home history")
	}
	loaded.Clear()
	if New(home, prefs).Last().Path != "" || len(loaded.Entries(saved, "")) != 1 {
		t.Fatal("clear must leave the launched workspace available")
	}
}

func TestRemember(t *testing.T) {
	l := New(t.TempDir(), preferences{})
	for i := range 30 {
		l.Remember(workspace.Workspace{File: fmt.Sprintf("/example/%d", i), State: workspace.State{Name: "project"}})
	}
	if len(l.Entries(nil, "")) != 12 || l.Last().Path != "/example/29" {
		t.Fatal(l.Last())
	}
}

func TestFilter(t *testing.T) {
	history := New(t.TempDir(), preferences{})
	file := "/example/bothy.yaml"
	history.Remember(workspace.Workspace{File: file, State: workspace.State{Name: "draft"}})
	history.Remember(workspace.Workspace{File: file, State: workspace.State{Name: "old", Environment: "preview"}})
	saved := []workspace.State{
		{Path: "/other/bothy.yaml", Name: "other", Runtime: "kind", Phase: "stopped"},
		{Path: file, Name: "shop", Environment: "preview", Runtime: "docker-desktop", Phase: "watching"},
	}
	for _, tc := range []struct {
		scope Scope
		query string
		want  []string
	}{
		{All, "", []string{"shop@preview", "draft", "other"}},
		{Recent, "", []string{"shop@preview", "draft"}},
		{Saved, "", []string{"other", "shop@preview"}},
		{Saved, "draft", nil},
		{Recent, "other", nil},
		{All, "old", nil},
		{Recent, " DOCKER Desktop ", []string{"shop@preview"}},
		{All, "not started", []string{"draft"}},
		{All, "stopped", []string{"other"}},
		{All, "default", []string{"draft", "other"}},
	} {
		rows := history.Filter(saved, tc.scope, tc.query)
		if len(rows) != len(tc.want) {
			t.Fatalf("Filter(%d,%q) = %v, want %v", tc.scope, tc.query, rows, tc.want)
		}
		for i, want := range tc.want {
			if rows[i].String() != want {
				t.Fatalf("Filter(%d,%q)[%d] = %v, want %q", tc.scope, tc.query, i, rows[i], want)
			}
		}
	}
}

func TestRuntime(t *testing.T) {
	for input, want := range map[string]string{
		"kind": "Kind", "docker-desktop": "Docker Desktop", "orbstack": "OrbStack", "minikube": "Minikube",
		"compose": "Compose", "apple": "Apple Container", "custom": "custom", "": "—",
	} {
		if got := Runtime(input); got != want {
			t.Errorf("Runtime(%q) = %q, want %q", input, got, want)
		}
	}
}
