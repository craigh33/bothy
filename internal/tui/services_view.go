package tui

import (
	"fmt"
	"strings"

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

	name := d.state.String()
	const label = "Service switches  /  "
	d.printAt(1, 0, d.accent, label+middle(name, d.width-len(label)-2))
	counts := fmt.Sprintf("%d enabled · %d disabled", enabled, len(e.Rows)-enabled)
	if profile := e.State().Profile; profile != "" {
		counts += " · " + profile
	}
	if d.updated.IsZero() || d.err != nil {
		d.printAt(1, 1, d.dim, middle(counts, d.width-2))
	} else {
		stamp := "Paused " + d.updated.Format("15:04:05")
		d.printAt(1, 1, d.dim, middle(counts, d.width-len(stamp)-3))
		d.printAt(d.width-len(stamp)-1, 1, d.warn, stamp)
	}
	d.switchList()
	d.editorFooter(changed)
}

func (d *frame) switchList() {
	e := d.editor
	const compactColumns, fullColumns = 31, 48
	const shortReserve, tallReserve = 8, 11
	headRow, room := 3, d.height-shortReserve
	nameWidth := d.width - compactColumns
	if d.width >= wideScreen {
		nameWidth = d.width - fullColumns
	}
	if d.height >= fullRows {
		headRow++
		room = d.height - tallReserve
		title := "Next start"
		if e.Watching() {
			title = "Config watch"
		}
		d.box(0, headRow-1, d.width, room+3, title, fmt.Sprintf("%d/%d", e.index+1, len(e.Rows)))
	}
	header := fmt.Sprintf("%-*s  %-10s  %-11s", nameWidth, "PROJECT", "SWITCH", "CHOICE")
	if d.width >= wideScreen {
		header += "  LAST SEEN"
	}
	d.printAt(5, headRow, d.dim, strings.TrimSpace(header))
	start := max(0, min(e.index-room/2, len(e.Rows)-room))
	for i := start; i < min(len(e.Rows), start+room); i++ {
		d.drawSwitch(i, headRow+1+i-start, nameWidth)
	}
}

func switchValue(enabled bool) string {
	if enabled {
		return "Enabled"
	}
	return "Disabled"
}

func (d *frame) editorFooter(changed int) {
	e := d.editor
	info := "Save for the next up or dev."
	if e.Watching() {
		info = "Save to reload the running dev session."
	}
	const footerHeight = 4
	d.printAt(1, d.height-footerHeight, d.dim, info)
	selected := e.Rows[e.index]
	diff := ""
	if e.Edited(e.index) {
		before := e.Saved(e.index)
		if before.Enabled != selected.Enabled {
			diff = "  " + switchValue(before.Enabled) + " → " + switchValue(selected.Enabled)
		}
	}
	d.printAt(1, d.height-3, d.base, middle(selected.Name, d.width-runewidth.StringWidth(diff)-2)+diff)
	back := "Esc back"
	if changed > 0 {
		d.printAt(1, d.height-2, d.warn, fmt.Sprintf("* %d unsaved", changed))
		back = "Esc discard"
	} else {
		d.keys(1, d.height-2, "a Actions", ": Commands")
	}
	if e.problem != "" {
		d.printAt(1, d.height-2, d.warn, runewidth.FillRight(middle(e.problem, d.width-2), d.width-2))
	}
	if d.width >= wideScreen {
		d.keys(1, d.height-1, "↑↓ Move", "Space toggle", "u Reset default", "Enter save", back)
	} else {
		d.keys(1, d.height-1, "Space toggle", "u Reset", "Enter save", "Esc")
	}
}

func (d *frame) drawSwitch(i, y, width int) {
	e := d.editor
	row := e.Rows[i]
	mark, edit := " ", " "
	state, style := switchValue(row.Enabled), d.base
	if !row.Enabled {
		style = d.dim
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
		middle(row.Name, width),
		state,
		choice,
	)
	if d.width >= wideScreen {
		line += "  " + d.liveState(row)
	}
	d.printAt(1, y, style, runewidth.FillRight(runewidth.Truncate(line, d.width-2, "…"), d.width-2))
	const switchColumn = 7
	if i != e.index && row.Enabled {
		d.printAt(width+switchColumn, y, d.good, state)
	}
	if i != e.index && e.Edited(i) {
		d.printAt(2, y, d.warn, "*")
	}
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
