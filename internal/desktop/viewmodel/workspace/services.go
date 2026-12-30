package workspace

import (
	"errors"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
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
	m.Problem = i18n.T("Save or discard service changes first.")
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

// StageDefaults routes the command palette through the same draft as row edits.
func (m *Workspace) StageDefaults(owner, projects string) error {
	if m.closed.Load() || m.Current.Owner != owner || m.Busy != "" || m.Selection == nil || m.Selection.Changed() {
		return errors.New(i18n.T("The workspace changed. Review the action again."))
	}
	next := *m.Selection
	next.Rows = slices.Clone(next.Rows)
	requested := map[string]bool{}
	if projects != "" {
		for name := range strings.SplitSeq(projects, ",") {
			requested[strings.TrimSpace(name)] = true
		}
	}
	for i, row := range next.Rows {
		if projects != "" && !requested[row.Name] {
			continue
		}
		delete(requested, row.Name)
		if row.Override != "default" {
			if err := next.Reset(i); err != nil {
				return err
			}
		}
	}
	if len(requested) != 0 {
		return errors.New(i18n.T("Unknown project."))
	}
	m.Notice, m.Problem = "", ""
	if next.Changed() {
		m.saved, m.Selection = m.Selection, &next
	} else {
		m.Notice = "Already using defaults."
	}
	m.Page = WorkspacePage
	m.changed()
	return nil
}

// Save applies all staged changes atomically, preserving them on conflict.
func (m *Workspace) Save() {
	if m.closed.Load() || m.Page == LibraryPage || m.Busy != "" || m.Selection == nil || !m.Selection.Changed() {
		return
	}
	if !m.Selection.HasEnabled() {
		m.Problem = i18n.T("Keep at least one project enabled.")
		m.changed()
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
				m.Problem = i18n.T("Launch options changed. Discard your edits to reload the current settings.")
			case err != nil:
				m.Problem = err.Error()
			default:
				m.savedChoices(&next)
				m.Refresh()
			}
			m.changed()
		})
	}()
}

func (m *Workspace) savedChoices(next *app.Selection) {
	m.afterSave = true
	m.Notice = "Saved for next start."
	m.awaiting = nil
	if next.Watching() {
		m.watchID = next.State().WatchID
		m.awaiting = make(map[string]bool)
		for i, row := range m.Selection.Rows {
			if row.Enabled != m.Selection.Saved(i).Enabled {
				m.awaiting[row.Name] = row.Enabled
			}
		}
		m.Notice = "Saved."
	}
	m.ReloadPending = len(m.awaiting) > 0
	m.Selection, m.saved = next, nil
	m.Snapshot.Selections = slices.Clone(next.Rows)
}

// A write only requests a reload. The same watcher must report the new selection.
func (m *Workspace) observeReload(s app.Snapshot) {
	if !m.ReloadPending {
		return
	}
	state := s.State
	switch {
	case state.WatchID != m.watchID || !state.WatchConfig:
		m.ReloadPending = false
	case state.Phase == "starting":
		return
	case !state.Allows(workspace.Unwatch):
		m.ReloadPending = false
	case s.Err == nil:
		for name, enabled := range m.awaiting {
			if slices.Contains(state.Selected, name) != enabled {
				return
			}
		}
		m.ReloadPending = false
	}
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
