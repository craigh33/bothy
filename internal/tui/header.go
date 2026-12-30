package tui

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

const (
	brandWidth    = 46
	brandHeight   = 7
	filterKey     = "/ Filter"
	updatesRow    = 6
	workspacePage = "F1 Workspace"
	libraryPage   = "F2 Library"
	consolePage   = "F3 Console"
)

func (d *frame) drawBrand() {
	x := d.width - brandWidth
	for i, line := range []string{
		`        ( `,
		`         )   ✶`,
		`    /\___||___`,
		`   /  \_______\`,
		`  /____\_______\`,
		`  | ▪ || ▪   ▪ |`,
		`__|___||_______|__`,
	} {
		style := d.edge
		if i >= 2 && i < 5 {
			style = d.good
		}
		d.printAt(x, i+1, style, line)
	}
	const windows = 6
	for _, col := range []int{4, 9, 13} {
		d.printAt(x+col, windows, d.warn, "▪")
	}
	const word = 18
	for i, line := range []string{
		"█▀▀▄ ▄▀▀▀▄ ▀▀█▀▀ █   █ █   █",
		"█▀▀▄ █   █   █   █▀▀▀█  ▀█▀ ",
		"▀▀▀  ▀▀▀▀▀   ▀   ▀   ▀   ▀  ",
	} {
		d.printAt(x+word, i+3, d.good, line)
	}
}

func (d *frame) navigation() {
	x := 1
	for i, label := range []string{workspacePage, libraryPage, consolePage} {
		style := d.dim
		if (i == 0 && !d.picker && !d.console) || (i == 1 && d.picker) || (i == 2 && !d.picker && d.console) {
			style = d.active
		}
		d.printAt(x, 0, style, " "+label+" ")
		x += len(label) + 3
	}
	const hints = 27
	if d.width >= wideScreen {
		d.keys(d.width-hints, 0, ": Commands", "? Help", "q Quit")
	}
}

func (d *frame) activity() (string, tcell.Style) {
	switch {
	case d.err != nil:
		return "STALE", d.warn
	case d.paused:
		return "PAUSED", d.warn
	case d.updated.IsZero():
		return "LOADING", d.dim
	case d.state.Phase == watchingPhase && d.state.WatchConfig:
		return "CONFIG WATCH", d.good
	case d.state.Phase != runningPhase:
		return strings.ToUpper(d.state.Phase), d.dim
	default:
		return "● LIVE", d.good
	}
}

func (d *frame) illustrated() bool {
	const spacious = 26
	const columns = 117
	return !d.console && d.width >= columns && d.height >= spacious && len(d.rows) > 0
}
func (d *frame) heading() int {
	d.navigation()
	mode, style := d.activity()
	top := 2
	if d.illustrated() {
		d.drawBrand()
		d.metadata(mode, style)
		top = brandHeight + 2
	} else {
		d.compactHeading(mode, style)
	}
	if d.serviceSummary != "" {
		d.printAt(1, top, d.dim, runewidth.Truncate(d.serviceSummary, d.width-2, "…"))
		top++
	}
	return top
}

func (d *frame) compactHeading(mode string, style tcell.Style) {
	if !d.updated.IsZero() && d.width >= wideScreen {
		mode += "  " + d.updated.Format("15:04:05")
	}
	x := d.width - runewidth.StringWidth(mode) - 2
	name := d.state.String()
	for _, value := range []string{strings.TrimSpace(d.state.Runtime + "  " + d.state.Cluster), d.state.Namespace} {
		if value == "" {
			continue
		}
		next := name + "  ·  " + value
		if runewidth.StringWidth(next) > x-3 {
			break
		}
		name = next
	}
	d.printAt(2, 1, d.base.Bold(true), middle(name, x-3))
	d.printAt(x, 1, style, mode)
}

func (d *frame) metadata(mode string, style tcell.Style) {
	const keyColumn = 37
	const valueColumn = 14
	const row = 2
	for i, label := range []string{"Workspace", "Runtime", "Cluster", "Namespace", "Updates"} {
		d.printAt(2, i+row, d.accent, label)
	}
	for i, value := range []string{d.state.String(), d.state.Runtime, d.state.Cluster, d.state.Namespace} {
		d.printAt(valueColumn, i+row, d.base.Bold(i == 0), middle(value, keyColumn-valueColumn-1))
	}
	if !d.updated.IsZero() {
		mode += "  " + d.updated.Format("15:04:05")
	}
	d.printAt(valueColumn, updatesRow, style, mode)
	for i, hint := range []string{"a Actions", "t Switches", "w Library", "Space Pause", filterKey} {
		if hint == "Space Pause" && d.paused {
			hint = "Space Resume"
		}
		d.keys(keyColumn, i+row, hint)
	}
	const secondColumn = 53
	for i, hint := range []string{"↑↓ Select service", "r Restart service", "s Shell", "Tab Next view", "e Events"} {
		d.keys(secondColumn, i+row, hint)
	}
}

func (d *frame) inventory() (string, string) {
	ready, restarts := 0, 0
	for _, row := range d.rows {
		restarts += row.Restarts
		if row.Status == readyStatus || row.Status == completedStatus {
			ready++
		}
	}
	note := fmt.Sprintf("%d/%d ready", ready, len(d.rows))
	if !d.console && d.width >= wideScreen && restarts > 0 {
		note += fmt.Sprintf(" · Restarts %d", restarts)
	}
	return fmt.Sprintf("Services · %d", len(d.rows)), note
}
