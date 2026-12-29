package tui

import (
	"fmt"

	"github.com/mattn/go-runewidth"

	"github.com/craigh33/bothy/internal/workspace"
)

func (d *frame) drawEditor() {
	e := d.editor
	enabled, changed := 0, 0
	for i, row := range e.Rows {
		if row.Enabled {
			enabled++
		}
		if e.Edited(i) {
			changed++
		}
	}
	d.printAt(1, 0, d.accent, fmt.Sprintf("BOTHY   /   Service switches   ·   %s", d.state))
	counts := fmt.Sprintf("%d enabled   ·   %d disabled", enabled, len(e.Rows)-enabled)
	if profile := e.State().Profile; profile != "" {
		counts += "   ·   Profile " + profile
	}
	d.printAt(1, 1, d.base, counts)
	hint := "Saved choices apply on the next up or dev."
	if e.Watching() {
		hint = "Save to reload the running dev session."
	}
	d.printAt(1, 2, d.dim, hint)
	const maxName, headRow = 63, 4
	const compactColumns, fullColumns = 31, 53
	nameWidth := min(maxName, d.width-compactColumns)
	if d.width >= wideScreen {
		nameWidth = min(maxName, d.width-fullColumns)
	}
	header := fmt.Sprintf("    %-*s  %-10s  %s", nameWidth, "PROJECT", "SWITCH", "CHOICE")
	if d.width >= wideScreen {
		header = fmt.Sprintf("    %-*s  %-10s  %-11s  %s", nameWidth, "PROJECT", "SWITCH", "CHOICE", "LIVE STATE")
	}
	d.printAt(1, headRow, d.dim, header)
	const reserved = 8
	room := d.height - reserved
	start := max(0, min(e.index-room/2, len(e.Rows)-room))
	for i := start; i < min(len(e.Rows), start+room); i++ {
		d.drawSwitch(i, headRow+1+i-start, nameWidth)
	}
	info := fmt.Sprintf("%d/%d  %s", e.index+1, len(e.Rows), e.Rows[e.index].Name)
	d.printAt(1, d.height-3, d.base, info)
	message, style := fmt.Sprintf("* %d unsaved", changed), d.accent
	if changed == 0 {
		message, style = "u restores the profile or project default.", d.dim
	}
	if e.problem != "" {
		message, style = e.problem, d.warn
	}
	d.printAt(1, d.height-2, style, message)
	keys := "Space toggle  Enter save  Esc  a  : tools"
	if d.width >= wideScreen {
		keys = "↑↓ move  Space toggle  u reset  Enter save  Esc back  a actions  : tools"
	}
	d.printAt(1, d.height-1, d.accent, keys)
}

func (d *frame) drawSwitch(i, y, width int) {
	e := d.editor
	row := e.Rows[i]
	mark, edit := " ", " "
	state, style := "Disabled", d.dim
	if row.Enabled {
		state, style = "Enabled", d.good
	}
	if e.Edited(i) {
		edit = "*"
	}
	if i == e.index {
		mark, style = "›", d.focus
	}
	choice := "Default"
	if row.Preset {
		choice = "Preset"
	}
	if row.Override != "default" {
		choice = "Override"
	}
	if row.Pinned {
		choice = "Dev target"
	}
	line := fmt.Sprintf(
		"%s%s  %-*s  %-10s  %-11s",
		mark,
		edit,
		width,
		runewidth.Truncate(row.Name, width, "…"),
		state,
		choice,
	)
	if d.width >= wideScreen {
		line += "  " + d.liveState(row)
	}
	d.printAt(1, y, style, line)
}

func (d *frame) liveState(row workspace.ServiceSelection) string {
	if d.err != nil || d.updated.IsZero() {
		return "—"
	}
	for _, live := range d.rows {
		if live.Name == row.Name && live.Source != addonSource {
			return live.Status
		}
	}
	return "Not deployed"
}
