// Package workspace manages desktop workspace state independently of the graphical toolkit.
package workspace

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

// Workspace belongs to the UI thread. Workers receive copies and publish their results through dispatch.
type Workspace struct {
	broker                sharing.Broker
	Current               workspace.Workspace
	Snapshot              app.Snapshot
	Selection             *app.Selection
	View                  app.View
	Page                  Page
	HideMetrics           bool
	Opened                uint64
	Selected              string
	Busy, Notice, Problem string
	History               map[string][]status.Usage
	LastObserved          time.Time
	ReloadPending         bool

	Workspaces    []workspace.State
	InventoryHint string

	loading     bool
	home        string
	transition  func(workspace.Transition) error
	dispatch    func(func())
	changed     func()
	cancel      context.CancelFunc
	revision    uint64
	closed      atomic.Bool
	readProblem string
	saved       *app.Selection
	afterSave   bool
	awaiting    map[string]bool
	watchID     string
}

// NewWorkspace connects a client to a serial UI event loop.
func NewWorkspace(client app.Client, dispatch func(func()), changed func()) *Workspace {
	return &Workspace{
		broker:        sharing.Platform(),
		home:          client.Home,
		transition:    client.Transition,
		dispatch:      dispatch,
		changed:       changed,
		InventoryHint: "Open a project to begin.",
		History:       make(map[string][]status.Usage),
	}
}

const opening = "Opening workspace…"

// Open loads another workspace without replacing the current one until its identity is verified.
func (m *Workspace) Open(w workspace.Workspace) {
	if m.closed.Load() || m.Busy != "" && m.Busy != opening || m.rejectDirty() {
		return
	}
	if m.home != "" && w.Home != m.home {
		m.cancelRead()
		m.Busy = ""
		m.Problem = i18n.T("This workspace belongs to another Bothy home.")
		m.changed()
		return
	}
	m.Busy, m.Notice, m.Problem = opening, "", ""
	m.read(w, true)
	m.changed()
}

// Refresh skips overlapping reads so a slow cluster can still finish a request.
func (m *Workspace) Refresh() {
	if m.closed.Load() || m.Busy != "" || m.cancel != nil || m.Current.File == "" {
		return
	}
	m.read(m.Current, false)
}

// Select replaces any pending detail request and clears output belonging to the previous selection.
func (m *Workspace) Select(name string, view app.View) {
	if m.Snapshot.ExternalOwner(name) != "" && serviceDetails(view) {
		view = app.Overview
	}
	if m.closed.Load() || m.Busy != "" || m.Current.File == "" || name == m.Selected && view == m.View {
		return
	}
	m.Selected, m.View = name, view
	m.Notice, m.Problem = "", ""
	m.Snapshot.Logs, m.Snapshot.Events, m.Snapshot.Grafana, m.Snapshot.DetailErr = nil, nil, nil, nil
	m.Snapshot.Selected = slices.IndexFunc(m.Snapshot.Rows, func(r status.Service) bool { return r.Name == name })
	m.read(m.Current, false)
	m.changed()
}

// A dev worker can outlive the UI. Check both before dispatch and when a queued callback runs.
func (m *Workspace) post(update func()) {
	if m.closed.Load() {
		return
	}
	m.dispatch(func() {
		if !m.closed.Load() {
			update()
		}
	})
}

func (m *Workspace) cancelRead() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
		// An earlier result may already be queued on the UI thread.
		m.revision++
	}
}

func (m *Workspace) read(w workspace.Workspace, replace bool) {
	const timeout = 8 * time.Second
	m.cancelRead()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	m.cancel = cancel
	revision, selected, view := m.revision, m.Selected, m.View
	if replace {
		selected, view = "", app.Overview
	} else if selected != "" && m.Snapshot.Selected < 0 && serviceDetails(view) {
		// Inspect otherwise falls back to the first live row when a service is disabled.
		view = app.Overview
	}
	request := app.Inspection{Selected: selected, View: view, WithUsage: replace && !m.HideMetrics || m.ChartsVisible()}
	loadSelection := replace || m.Selection == nil || !m.Selection.Changed()
	go func() {
		defer cancel()
		current, err := app.Open(w)
		s := app.Snapshot{Err: err}
		if err == nil {
			s = request.Read(ctx, current)
		}
		var selection *app.Selection
		if loadSelection && !s.Updated.IsZero() && s.SelectionErr == nil {
			selection, s.SelectionErr = app.OpenSelection(current)
		}
		m.post(func() {
			if m.revision != revision {
				return
			}
			m.cancel, m.Busy = nil, ""
			m.receive(current, s, selection, replace)
			m.changed()
		})
	}()
}

func (m *Workspace) receive(w workspace.Workspace, s app.Snapshot, selection *app.Selection, replace bool) {
	if replace && s.State.Namespace == "" && s.SelectionErr != nil {
		m.Problem = s.SelectionErr.Error()
		return
	}
	if replace && !s.Updated.IsZero() {
		m.Selection, m.saved, m.Selected, m.View = nil, nil, "", app.Overview
		m.Page = WorkspacePage
		m.Opened++
		clear(m.History)
		m.ReloadPending, m.afterSave, m.awaiting = false, false, nil
	}
	m.matchSelection(&s)
	m.updateMessage(s)
	if s.Updated.IsZero() {
		if !replace {
			m.Snapshot.Err = s.Err
		}
		return
	}
	w.State = s.State
	m.Current = w
	if selection != nil && (m.Selection == nil || !m.Selection.Changed()) {
		m.Selection = selection
	}
	if s.Err != nil && !replace && !m.Snapshot.Updated.IsZero() && reflect.DeepEqual(m.Snapshot.State, s.State) {
		m.Snapshot.Err = s.Err
		m.Snapshot.Selections, m.Snapshot.SelectionErr = s.Selections, s.SelectionErr
		m.Snapshot.External = s.External
		return
	}
	m.LastObserved = time.Time{}
	if s.Err == nil {
		m.LastObserved = s.Updated
	}
	m.observeReload(s)
	m.recordUsage(s)
	m.Snapshot = s
}

func (m *Workspace) updateMessage(s app.Snapshot) {
	phase := s.State.Phase
	if s.Updated.IsZero() {
		phase = m.Current.State.Phase
	}
	// A detached watch can fail after its startup notification.
	failed := phase == "failed"
	if phase != m.Current.State.Phase || failed {
		m.Notice = ""
	}
	actionFailed := m.Problem != "" && m.Problem != m.readProblem
	if actionFailed && !failed {
		return
	}
	m.readProblem = ""
	if err := errors.Join(s.Err, s.SelectionErr, s.DetailErr); err != nil {
		m.readProblem = err.Error()
		if m.afterSave {
			m.readProblem = i18n.T("Saved · Refresh failed. %s", m.readProblem)
		}
	} else {
		m.afterSave = false
	}
	if failed {
		if actionFailed {
			m.readProblem = m.Problem
		}
		if m.readProblem == "" {
			m.readProblem = i18n.T("Check workspace warnings.")
		}
		m.readProblem = i18n.T("Launch failed. %s", m.readProblem)
	}
	m.Problem = m.readProblem
}

// Transition runs a confirmed lifecycle action against the exact launch shown to the user.
func (m *Workspace) Transition(action string, reviewed workspace.Workspace) {
	if m.closed.Load() || m.Busy != "" || m.rejectDirty() {
		return
	}
	w := m.Current
	if m.home == "" || reviewed.Home != m.home || w.File != reviewed.File || w.Namespace != reviewed.Namespace ||
		!reflect.DeepEqual(w.State, reviewed.State) {
		m.Problem = i18n.T("The workspace changed. Review the action again.")
		m.changed()
		return
	}
	if w.File == "" || !w.State.Allows(action) {
		m.Problem = i18n.T("This action is unavailable for the current workspace.")
		m.changed()
		return
	}
	change := workspace.Transition{
		Action: action, File: reviewed.File, Namespace: reviewed.Namespace, State: reviewed.State,
	}
	m.cancelRead()
	m.Busy, m.Notice, m.Problem = "Updating workspace…", "", ""
	m.changed()
	go func() {
		err := m.transition(change)
		m.post(func() {
			m.Busy = ""
			if err != nil {
				m.Problem = err.Error()
			} else {
				clear(m.History)
				m.Notice = map[string]string{
					workspace.Start: "Workspace started.", workspace.Stop: "Workspace stopped.",
					workspace.Restart: "Workspace restarted.", workspace.Watch: "Config watch enabled.",
					workspace.Unwatch: "Config watch disabled.",
				}[action]
			}
			m.Refresh()
			m.changed()
		})
	}()
}

// Close cancels inspection and ignores late completions. Running dev sessions stay independent.
func (m *Workspace) Close() {
	m.closed.Store(true)
	m.cancelRead()
}
