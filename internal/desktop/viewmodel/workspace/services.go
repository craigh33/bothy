package workspace

import (
	"errors"
	"slices"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/status"
)

func serviceDetails(view app.View) bool {
	return view == app.Logs || view == app.Previous || view == app.Events || view == app.Grafana
}

func (m *Workspace) matchSelection(s *app.Snapshot) {
	if m.Selected == "" {
		switch {
		case len(s.Rows) > 0:
			m.Selected = s.Rows[s.Selected].Name
		case len(s.Selections) > 0:
			m.Selected = s.Selections[0].Name
		}
	}
	s.Selected = slices.IndexFunc(s.Rows, func(r status.Service) bool { return r.Name == m.Selected })
	if s.Selected < 0 && serviceDetails(m.View) {
		s.Logs, s.Events, s.Grafana, s.DetailErr = nil, nil, nil, nil
	}
}

func (m *Workspace) rejectDirty() bool {
	if m.Selection == nil || !m.Selection.Changed() {
		return false
	}
	m.Problem = "Save or discard service changes first."
	m.changed()
	return true
}

// Toggle stages a change in the enabled state of a project.
func (m *Workspace) Toggle(index int) { m.edit(index, false) }

// Reset stages the profile or project default for this project.
func (m *Workspace) Reset(index int) { m.edit(index, true) }

func (m *Workspace) edit(index int, reset bool) {
	if m.closed.Load() || m.Busy != "" || m.Selection == nil {
		return
	}
	m.Problem, m.Notice = "", ""
	if !m.Selection.Changed() {
		m.saved = m.Selection
		next := *m.saved
		next.Rows = slices.Clone(next.Rows)
		m.Selection = &next
	}
	edit := m.Selection.Toggle
	if reset {
		edit = m.Selection.Reset
	}
	if err := edit(index); err != nil {
		m.Problem = err.Error()
	}
	if !m.Selection.Changed() {
		m.saved = nil
	}
	m.changed()
}

// Save applies all staged changes atomically, preserving them on conflict.
func (m *Workspace) Save() {
	if m.closed.Load() || m.Busy != "" || m.Selection == nil || !m.Selection.Changed() {
		return
	}
	m.cancelRead()
	m.Busy, m.Notice, m.Problem = "Saving services…", "", ""
	// Selection.Save refreshes its receiver. The UI must keep reading its own rows in the meantime.
	next := *m.Selection
	next.Rows = slices.Clone(next.Rows)
	m.changed()
	go func() {
		err := next.Save()
		m.post(func() {
			m.Busy = ""
			switch {
			case errors.Is(err, app.ErrLaunchChanged):
				m.Problem = "Launch options changed. Discard your edits to reload the current settings."
			case err != nil:
				m.Problem = err.Error()
			default:
				m.Selection, m.saved = &next, nil
				m.Snapshot.Selections = slices.Clone(next.Rows)
				m.Notice = "Services saved for the next launch."
				if next.Watching() {
					m.Notice = "Services saved. The config watcher will apply the changes."
				}
				m.Refresh()
			}
			m.changed()
		})
	}()
}

// Discard immediately restores the last known settings, then fetches concurrent changes.
func (m *Workspace) Discard() {
	if m.closed.Load() || m.Busy != "" || m.saved == nil {
		return
	}
	m.cancelRead()
	m.Notice, m.Problem = "", ""
	m.Selection, m.saved = m.saved, nil
	m.Refresh()
	m.changed()
}
