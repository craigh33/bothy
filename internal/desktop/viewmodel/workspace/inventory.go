package workspace

import "github.com/craigh33/bothy/internal/app"

// RefreshInventory loads the sidebar without blocking inspection of the active workspace.
func (m *Workspace) RefreshInventory() {
	if m.closed.Load() || m.loading {
		return
	}
	m.loading = true
	go func() {
		items, incomplete, err := app.Workspaces(m.home)
		m.post(func() {
			m.loading = false
			switch {
			case err != nil:
				m.InventoryHint = err.Error()
			case incomplete:
				m.InventoryHint = "Some workspace files are unreadable."
			case len(items) == 0:
				m.InventoryHint = "No saved workspaces yet."
			default:
				m.InventoryHint = ""
			}
			if err == nil {
				m.Workspaces = items
			}
			m.changed()
		})
	}()
}
