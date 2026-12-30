package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mattn/go-runewidth"
)

func (d *frame) drawWorkspace() {
	y := d.heading()
	if d.state.Phase == stoppedPhase && d.err == nil && d.view == overview {
		d.printAt(1, y+1, d.base, "Press a to start or watch this workspace.")
		d.printAt(1, d.height-2, d.dim, d.message)
		d.footer()
		return
	}
	x := 0
	const splitWidth = 98
	const railWidth = 35
	if !d.console {
		y = d.serviceTable(y)
	} else if d.width >= splitWidth && d.height >= fullRows && len(d.rows) > 0 {
		d.rail(y, railWidth)
		x = railWidth + 2
	}
	d.inspector(x, y)
	d.footer()
}

func (d *frame) inspector(x, y int) {
	width := d.width - x
	title := d.view.String()
	note := ""
	if d.view != warnings && len(d.rows) > 0 {
		row := d.rows[d.index]
		title = row.Name + " / " + title
		if keys := slices.Sorted(maps.Keys(row.Endpoints)); d.view != overview && len(keys) > 0 {
			note = row.Endpoints[keys[0]]
		}
	}
	if d.filter != "" {
		title += " · /" + d.filter
	}
	const tabsWidth = 58
	pane := d.view
	if pane == previous {
		pane = logs
	}
	if pane == warnings {
		pane = events
	}
	if width >= tabsWidth && d.height >= fullRows {
		left := x + 1
		for i, tab := range []string{"1 Overview", "2 Logs", "3 Events", "4 Metrics", "5 Grafana"} {
			style := d.dim
			if int(pane) == i {
				style = d.active
			}
			d.printAt(left, y, style, " "+tab+" ")
			left += len(tab) + 3
		}
		y++
	}
	room := d.height - y - 3
	if d.height >= fullRows {
		d.box(x, y, width, room+1, title, note)
		x++
		width -= 2
		room--
	} else {
		d.printAt(x+1, y, d.accent, middle(title, width-2))
	}
	d.drawDetails(x+1, y+1, width-2, room)
}

func (d *frame) drawDetails(x, y, width, room int) {
	visible := d.visibleLines(width)
	maxOffset := max(0, len(visible)-room)
	start := min(maxOffset, d.offset)
	if start < 0 {
		start = 0
		if d.view == logs || d.view == previous || d.view == events || d.view == warnings {
			start = maxOffset
		}
	}
	d.start, d.page = start, room
	for i := start; i < min(len(visible), start+room); i++ {
		style := d.base
		switch {
		case d.err != nil || d.detailErr != nil || strings.Contains(visible[i], " Warning "):
			style = d.warn
		case d.view == overview && strings.Contains(visible[i], " → "):
			style = d.accent
		}
		d.printAt(x, y+i-start, style, runewidth.Truncate(visible[i], width, "…"))
	}
	msg := d.message
	if msg == "" && maxOffset > 0 {
		msg = fmt.Sprintf("Lines %d–%d of %d    PgUp/PgDn scroll", start+1, start+room, len(visible))
	}
	d.printAt(1, d.height-2, d.dim, runewidth.Truncate(msg, d.width-2, "…"))
}

func (d *frame) footer() {
	y := d.height - 1
	switch {
	case d.searching:
		const label = "Filter  "
		d.printAt(1, y, d.accent, label+runewidth.TruncatePrefix(d.filter+"▏", d.width-2-len(label), "…"))
	case d.confirm != "":
		const confirm = " · y confirm · Esc cancel"
		const restart = "Restart "
		d.printAt(
			1,
			y,
			d.warn,
			restart+middle(d.confirm, d.width-len(restart)-runewidth.StringWidth(confirm)-2)+confirm,
		)
	case d.width < wideScreen:
		d.keys(1, y, "a Actions", "t Switches", ": Tools", "? Help", "q")
	case d.illustrated():
		d.keys(
			1,
			y,
			"l Logs",
			"v Previous",
			"L Follow",
			"E Warnings",
			"m Metrics",
			"g Grafana",
			"d Database",
			"PgUp/PgDn Scroll",
		)
	default:
		hints := []string{"a Actions", "t Switches", "Tab View", filterKey}
		if d.view == logs || d.view == previous {
			hints = []string{"L Follow", "v Previous", filterKey, "PgUp/PgDn Scroll"}
		}
		if d.paused {
			hints = append(hints, "Space Resume")
		} else {
			hints = append(hints, "Space Pause")
		}
		d.keys(1, y, hints...)
	}
}
