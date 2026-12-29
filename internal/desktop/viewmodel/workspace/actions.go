package workspace

import (
	"slices"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

// Change describes a lifecycle action and the consequences to show before applying it.
type Change struct{ Action, Title, Warning string }

// Actions returns the workspace operations shown in the toolbar.
func Actions(s workspace.State) []Change {
	const teardown = "This stops active watches and may remove Helm-managed data."
	watch := Change{
		workspace.Watch,
		"Watch config",
		"Trust this project? Saved changes can trigger builds, jobs and Helm removals. The watch continues after you quit.",
	}
	if s.Allows(workspace.Unwatch) {
		watch = Change{workspace.Unwatch, "Disable watch", "Return to a regular launch. " + teardown}
	}
	return []Change{
		{workspace.Start, "Start", "Start services with the saved options and run configured jobs?"},
		{workspace.Stop, "Stop", teardown},
		{workspace.Restart, "Restart", "Restart the entire workspace? " + teardown},
		watch,
	}
}

// ServiceActions lists commands that apply to the selected row.
func (m *Workspace) ServiceActions() []app.Tool {
	if m.Snapshot.ExternalOwner(m.Selected) != "" {
		return nil
	}
	var actions []app.Tool
	for _, tool := range app.Tools(m.Current, m.Selected) {
		switch tool.ID {
		case app.Connect:
			if !slices.ContainsFunc(tool.Fields, func(f app.Field) bool {
				return f.Key == app.Service && f.Default == m.Selected && m.Selected != ""
			}) {
				continue
			}
		case app.Shell, app.Follow, app.Restart, app.Source, "repair":
		default:
			continue
		}
		actions = append(actions, tool)
	}
	return actions
}
