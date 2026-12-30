package workspace

import (
	"errors"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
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

func TestSaveLastProject(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	m.Toggle(0)
	m.Toggle(1)
	m.Save()
	if m.Busy != "" || !strings.Contains(m.Problem, "at least one") || !m.Selection.Changed() {
		t.Fatal("accepted an empty launch", m.Busy, m.Problem)
	}
	if overrides, err := w.ServiceOverrides(); err != nil || len(overrides) > 0 {
		t.Fatal(overrides, err)
	}
}

func TestRefreshAfterSave(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	last := m.LastObserved
	m.Toggle(0)
	m.Save()
	save := q.next(t)
	if err := os.WriteFile(w.StatePath, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	save()
	q.next(t)()
	if !strings.Contains(m.Problem, "Saved · Refresh failed") || m.Selection.Changed() || m.LastObserved != last {
		t.Fatal("lost the saved state", m.Selection.Rows, m.Problem)
	}
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	m.Refresh()
	q.next(t)()
	if m.Problem != "" || m.LastObserved.Equal(last) || m.Selection.Saved(0).Enabled {
		t.Fatal("refresh did not recover", m.Selection.Rows, m.Problem)
	}
}

func TestWatchedReload(t *testing.T) {
	m, w, q := testModel(t)
	w.State.Path, w.State.Namespace = w.File, w.Namespace
	w.State.Runtime, w.State.Cluster = "kind", "bothy"
	w.State.WatchID, w.State.WatchConfig, w.State.Phase = "watch-1", true, "watching"
	w.State.Selected = []string{"api", "web"}
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	var err error
	m.Selection, err = app.OpenSelection(w)
	if err != nil {
		t.Fatal(err)
	}
	m.Toggle(0)
	m.Save()
	q.next(t)()
	if !m.ReloadPending || m.Selection.Changed() {
		t.Fatal("watch save did not await observation")
	}
	s := app.Snapshot{State: w.State, Updated: time.Now()}
	m.receive(w, s, nil, false)
	if !m.ReloadPending {
		t.Fatal("old launch reported a reload")
	}
	s.State.Selected = []string{"web"}
	s.Err = errors.New("cluster unavailable")
	m.receive(w, s, nil, false)
	if !m.ReloadPending {
		t.Fatal("failed inspection reported a reload")
	}
	s.Err = nil
	m.receive(w, s, nil, false)
	if m.ReloadPending {
		t.Fatal("watched launch still pending after successful observation")
	}
}

func TestStageDefaults(t *testing.T) {
	m, w, q := testModel(t)
	if err := os.WriteFile(
		w.File,
		[]byte("name: shop\nprojects: {api: {image: nginx}, web: {image: nginx, deploy: false}}\n"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	if err := w.SetServices([]string{"web"}, "enable"); err != nil {
		t.Fatal(err)
	}
	if err := w.SetServices([]string{"api"}, "disable"); err != nil {
		t.Fatal(err)
	}
	m.Open(w)
	q.next(t)()
	m.Navigate(LibraryPage)
	if err := m.StageDefaults(w.Owner, "web,missing"); err == nil || m.Selection.Changed() {
		t.Fatal("partial reset")
	}
	if err := m.StageDefaults(w.Owner, "web"); err != nil {
		t.Fatal(err)
	}
	if m.Page != WorkspacePage || m.Selection.HasEnabled() {
		t.Fatal("did not stage last service")
	}
	m.Save()
	if m.Problem == "" || m.Busy != "" || !m.Selection.Changed() {
		t.Fatal("saved no enabled services")
	}
	m.Discard()
	q.next(t)()
	if err := m.StageDefaults(w.Owner, ""); err != nil {
		t.Fatal(err)
	}
	if !m.Selection.HasEnabled() || !m.Selection.Changed() {
		t.Fatal("did not stage defaults")
	}
	if got, err := w.ServiceOverrides(); err != nil || !maps.Equal(got, map[string]bool{"api": false, "web": true}) {
		t.Fatal(got, err)
	}
}
