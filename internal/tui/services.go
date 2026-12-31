package tui

import (
	"errors"
	"slices"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

const saveFirst = "Save or cancel service changes first."

type serviceEditor struct {
	*app.Selection

	index   int
	problem string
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
			e.problem = saveFirst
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
