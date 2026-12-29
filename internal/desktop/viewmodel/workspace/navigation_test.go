package workspace

import (
	"testing"

	"github.com/craigh33/bothy/internal/app"
)

func TestNavigate(t *testing.T) {
	m, w, q := testModel(t)
	m.Open(w)
	q.next(t)()
	if m.Page != WorkspacePage || m.Opened != 1 || m.Selection == nil {
		t.Fatal("explicit project did not open in Workspace")
	}
	m.Toggle(1)
	name := m.Selected
	m.Navigate(ConsolePage)
	q.next(t)()
	if m.View != app.Logs || m.Page != ConsolePage || !m.ChartsVisible() {
		t.Fatal("missing console logs and charts")
	}
	m.ToggleMetrics()
	if m.ChartsVisible() {
		t.Fatal("hidden metrics still requested")
	}
	m.Navigate(LibraryPage)
	if m.ChartsVisible() {
		t.Fatal("library requested measurements")
	}
	m.Save()
	if m.Busy != "" || !m.Selection.Changed() {
		t.Fatal("library saved a hidden service draft")
	}
	m.Navigate(WorkspacePage)
	q.next(t)()
	if m.Selected != name || !m.Selection.Changed() || m.Current.File != w.File {
		t.Fatal("navigation lost the draft or target")
	}
	other, err := app.Project(w.Home, w.File, "other")
	if err != nil {
		t.Fatal(err)
	}
	m.Open(other)
	if m.Current.Owner != w.Owner || m.Problem == "" {
		t.Fatal("a new environment bypassed the draft guard")
	}
	m.Discard()
	q.next(t)()
	m.Open(other)
	q.next(t)()
	if m.Busy != "" || m.Page != WorkspacePage || m.Current.Owner == w.Owner || m.Opened != 2 {
		t.Fatal(m.Current.State, m.Busy, m.Problem)
	}
}
