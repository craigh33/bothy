package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

type serviceEditor struct {
	*app.Selection

	index   int
	problem string
}

func serviceSummary(data app.Snapshot) string {
	if data.SelectionErr != nil {
		return "Service settings unavailable · t details"
	}
	var external, disabled, groups []string
	for _, row := range data.External {
		external = append(external, row.Name+" ("+string(row.Owner)+")")
	}
	if len(external) > 0 {
		groups = append(groups, "Read-only   "+strings.Join(external, ", "))
	}
	for _, row := range data.Selections {
		if !row.Enabled {
			disabled = append(disabled, row.Name)
		}
	}
	if len(disabled) > 0 {
		groups = append(groups, fmt.Sprintf("Disabled (%d)   %s", len(disabled), strings.Join(disabled, ", ")))
	}
	return strings.Join(groups, "   ·   ")
}

func (d *dashboardSession) openServices() {
	selection, err := app.OpenSelection(d.w)
	if err != nil {
		d.message = err.Error()
		return
	}
	d.cancelRefresh()
	d.refresh = false
	d.state = selection.State()
	selected := d.selected()
	d.editor = &serviceEditor{
		Selection: selection,
		index: max(0, slices.IndexFunc(selection.Rows, func(row workspace.ServiceSelection) bool {
			return row.Name == selected
		})),
	}
}

func (d *dashboardSession) editServices(key rune) {
	e := d.editor
	e.problem = ""
	switch key {
	case 'a':
		if e.Changed() {
			e.problem = "Save or cancel service changes first."
			return
		}
		d.openActions()
		if d.actions != nil {
			d.editor = nil
		} else {
			e.problem = d.message
		}
	case 'j':
		e.index = min(e.index+1, len(e.Rows)-1)
	case 'k':
		e.index = max(0, e.index-1)
	case ' ', 'u':
		e.change(key)
	case '\x1b':
		d.editor = nil
		d.refresh = true
	case '\r':
		d.saveServices()
	}
}

func (e *serviceEditor) change(key rune) {
	change := e.Toggle
	if key == 'u' {
		change = e.Reset
	}
	if err := change(e.index); errors.Is(err, app.ErrPinned) {
		e.problem = "Named in bothy dev. Always on this session."
	} else if err != nil {
		e.problem = err.Error()
	}
}

func (d *dashboardSession) saveServices() {
	e := d.editor
	if err := e.Save(); err != nil {
		e.problem = err.Error()
		if errors.Is(err, app.ErrLaunchChanged) {
			e.problem = "Launch changed. Reopen service switches."
		}
		return
	}
	d.editor = nil
	d.refresh = true
	d.message = "Saved for the next up or dev."
	if e.Watching() {
		d.message = "Saved. The config watcher will apply changes."
	}
}
