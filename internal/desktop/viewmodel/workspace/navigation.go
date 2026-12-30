package workspace

import "github.com/craigh33/bothy/internal/app"

// Page controls the desktop layout independently of the selected data source.
type Page uint8

const (
	WorkspacePage Page = iota
	LibraryPage
	ConsolePage
)

// Navigate keeps the active service and draft while changing the layout.
func (m *Workspace) Navigate(page Page) {
	if m.closed.Load() || m.Current.File == "" || m.Busy != "" || m.Page == page {
		return
	}
	m.Page = page
	if page == ConsolePage && m.Snapshot.ExternalOwner(m.Selected) == "" && m.Snapshot.State.Compose == nil &&
		m.View != app.Logs &&
		m.View != app.Previous &&
		m.View != app.Events {
		m.Select(m.Selected, app.Logs)
		return
	}
	if page != LibraryPage {
		m.Refresh()
	}
	m.changed()
}

// ChartsVisible limits optional measurements to a visible inspector.
func (m *Workspace) ChartsVisible() bool {
	switch m.Page {
	case WorkspacePage, ConsolePage:
		return !m.HideMetrics && m.Snapshot.State.Compose == nil && m.View != app.Warnings
	case LibraryPage:
		return false
	}
	return false
}

// ToggleMetrics expands or collapses the dashboard’s service measurements.
func (m *Workspace) ToggleMetrics() {
	m.HideMetrics = !m.HideMetrics
	if !m.HideMetrics {
		m.Refresh()
	}
	m.changed()
}
