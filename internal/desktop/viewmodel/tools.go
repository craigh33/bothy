package viewmodel

import (
	"fmt"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

// Catalog holds the workspace and service the user was viewing when opening Tools.
type Catalog struct {
	Target workspace.Workspace
	Items  []app.Tool
}

// NewCatalog uses the shared client to determine which commands are available.
func NewCatalog(w workspace.Workspace, selected string) Catalog {
	return Catalog{Target: w, Items: app.Tools(w, selected)}
}

// Search matches natural titles and CLI names, with exact command matches first.
func (c Catalog) Search(query string) []app.Tool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return c.Items
	}
	var hits []app.Tool
	for _, t := range c.Items {
		label := strings.ToLower(t.Title + " " + t.Group + " " + t.ID)
		if t.Group == "Database" {
			label += " db " + t.ID
		}
		if t.ID == q || "db "+t.ID == q && t.Group == "Database" {
			hits = slices.Insert(hits, 0, t)
		} else if strings.Contains(label, q) {
			hits = append(hits, t)
		}
	}
	return hits
}

// Review lists the effective inputs bound to a command, including service defaults.
func Review(w workspace.Workspace, tool app.Tool, plan app.Plan) string {
	var b strings.Builder
	b.WriteString(plan.Confirmation())
	if w.File != "" && tool.ID != app.Init {
		fmt.Fprintf(&b, "\n\nWorkspace   %s\n%s", w.State, w.File)
		if w.State.Cluster != "" {
			fmt.Fprintf(&b, "\nCluster   %s", w.State.Cluster)
		}
	}
	for _, field := range tool.Fields {
		if v := plan.Value(field.Key); v != "" {
			fmt.Fprintf(&b, "\n%s   %s", field.Label, v)
		}
	}
	return b.String()
}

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
