package workspace

import (
	"slices"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestActions(t *testing.T) {
	s := workspace.State{Phase: "watching", WatchConfig: true}
	if actions := Actions(s); actions[len(actions)-1].Action != workspace.Unwatch {
		t.Fatal("active config watch has no stop action")
	}
	s.Phase = "failed"
	if actions := Actions(s); actions[len(actions)-1].Action != workspace.Watch {
		t.Fatal("watch cannot be restarted after a failed launch")
	}
}

func TestServiceActions(t *testing.T) {
	m, w, _ := testModel(t)
	m.Current = w
	m.Current.State.Namespace = w.Namespace
	for name, want := range map[string]bool{"api": false, "postgres": true, "mysql": true, "postgis": true} {
		m.Selected = name
		got := slices.ContainsFunc(m.ServiceActions(), func(tool app.Tool) bool { return tool.ID == app.Connect })
		if got != want {
			t.Errorf("connect action for %s = %t", name, got)
		}
	}
}
