package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/workspace"
)

type serviceEditor struct {
	original, rows []workspace.ServiceSelection
	index          int
	options        config.Options
	watching       bool
	problem        string
}

func serviceOptions(state workspace.State) config.Options {
	switch state.Phase {
	case runningPhase, watchingPhase, "starting":
		return config.Options{Profile: state.Profile, Published: state.Published, Services: state.DevServices}
	default:
		return config.Options{Profile: state.Profile, Published: state.Published}
	}
}

func disabledSummary(w *workspace.Workspace) string {
	rows, err := w.ServiceSelections(serviceOptions(w.State))
	if err != nil {
		return "Service settings unavailable · t details"
	}
	var disabled []string
	for _, row := range rows {
		if !row.Enabled {
			disabled = append(disabled, row.Name)
		}
	}
	if len(disabled) == 0 {
		return ""
	}
	return fmt.Sprintf("Disabled (%d)   %s", len(disabled), strings.Join(disabled, ", "))
}

func (d *dashboardSession) openServices() {
	w := d.w
	if _, err := w.Open(w.State.Environment, w.Namespace, false); err != nil {
		d.message = err.Error()
		return
	}
	opts := serviceOptions(w.State)
	rows, err := w.ServiceSelections(opts)
	if err != nil {
		d.message = err.Error()
		return
	}
	d.cancelRefresh()
	d.refresh = false
	d.state = w.State
	if d.state.Name == "" {
		d.state.Name = d.w.State.Name
	}
	selected := d.selected()
	d.editor = &serviceEditor{
		original: rows,
		rows:     slices.Clone(rows),
		index: max(
			0,
			slices.IndexFunc(rows, func(row workspace.ServiceSelection) bool { return row.Name == selected }),
		),
		options:  opts,
		watching: w.State.Phase == watchingPhase && w.State.WatchConfig,
	}
}

func (d *dashboardSession) editServices(key rune) {
	e := d.editor
	e.problem = ""
	switch key {
	case 'a':
		if !slices.Equal(e.original, e.rows) {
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
		e.index = min(e.index+1, len(e.rows)-1)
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
	row := &e.rows[e.index]
	if row.Pinned {
		e.problem = "Named in bothy dev. Always on this session."
		return
	}
	if key == 'u' {
		row.Enabled, row.Override = row.Default, "default"
		return
	}
	row.Enabled = !row.Enabled
	switch {
	case row.Enabled == e.original[e.index].Enabled:
		row.Override = e.original[e.index].Override
	case row.Enabled:
		row.Override = "enabled"
	default:
		row.Override = "disabled"
	}
}

func (d *dashboardSession) saveServices() {
	e := d.editor
	w := d.w
	if _, err := w.Open(w.State.Environment, w.Namespace, false); err != nil {
		e.problem = err.Error()
		return
	}
	opts := serviceOptions(w.State)
	if opts.Profile != e.options.Profile || opts.Published != e.options.Published ||
		!slices.Equal(opts.Services, e.options.Services) {
		e.problem = "Launch changed. Reopen service switches."
		return
	}
	if err := w.SaveServiceSelections(opts, e.original, e.rows); err != nil {
		e.problem = err.Error()
		return
	}
	d.editor = nil
	d.refresh = true
	d.message = "Saved for the next up or dev."
	if w.State.Phase == watchingPhase && w.State.WatchConfig {
		d.message = "Saved. The config watcher will apply changes."
	}
}
