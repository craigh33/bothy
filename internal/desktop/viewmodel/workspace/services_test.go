package workspace

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestEditDuringRefresh(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	m.Refresh()
	pending := q.next(t)
	m.Toggle(0)
	pending()
	if !m.Selection.Changed() || m.Selection.Rows[0].Enabled {
		t.Fatal("refresh overwrote staged changes")
	}
	m.Open(w)
	if m.Problem == "" || m.Busy != "" {
		t.Fatal("opened another workspace with pending changes")
	}
	m.Transition(workspace.Start, m.Current)
	if m.Problem == "" || m.Busy != "" {
		t.Fatal("launched with unsaved edits")
	}
	m.Save()
	apply := q.next(t)
	if !m.Selection.Changed() || m.Busy == "" {
		t.Fatal("save updated the UI outside dispatch")
	}
	apply()
	q.next(t)()
	if m.Problem != "" || m.Notice == "" || m.Selection.Changed() || m.Selection.Rows[0].Enabled {
		t.Fatal("save did not publish service settings", m.Problem)
	}
	if got, err := w.ServiceOverrides(); err != nil || !maps.Equal(got, map[string]bool{"api": false}) {
		t.Fatal(got, err)
	}
	m.Reset(0)
	if !m.Selection.Rows[0].Enabled || !m.Selection.Changed() {
		t.Fatal("reset did not stage defaults")
	}
	m.Discard()
	if m.Selection.Changed() || m.Selection.Rows[0].Enabled {
		t.Fatal("discard did not restore last saved selection")
	}
	q.next(t)()
}

func TestSaveConflict(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	m.Toggle(0)
	if err := w.SetServices([]string{"api"}, "enable"); err != nil {
		t.Fatal(err)
	}
	m.Save()
	q.next(t)()
	if !strings.Contains(m.Problem, "api changed") || !m.Selection.Changed() {
		t.Fatal("conflict should preserve the user's edits", m.Problem)
	}
	m.Discard()
	q.next(t)()
	if m.Selection.Changed() || m.Selection.Rows[0].Override != "enabled" {
		t.Fatal("discard did not load concurrent changes", m.Selection.Rows)
	}
}

func TestDisabledSelection(t *testing.T) {
	m, w, q := testModel(t)
	if err := w.SetServices([]string{"api"}, "disable"); err != nil {
		t.Fatal(err)
	}
	m.Open(w)
	q.next(t)()
	for _, view := range []app.View{app.Events, app.Logs, app.Previous, app.Grafana} {
		m.Select("api", view)
		q.next(t)()
		s := app.Snapshot{
			State: w.State, Rows: []status.Service{{Name: "web"}}, Updated: time.Now(),
			Logs: []string{"web logs"}, Events: []string{"web event"}, Grafana: &app.GrafanaEndpoints{},
			DetailErr: errors.New("unrelated service"),
		}
		m.receive(w, s, nil, false)
		got := m.Snapshot
		if m.Selected != "api" || got.Selected != -1 || got.Logs != nil || got.Events != nil ||
			got.Grafana != nil || got.DetailErr != nil || m.Problem != "" {
			t.Fatal("showed another project's details", view, got)
		}
	}
}
