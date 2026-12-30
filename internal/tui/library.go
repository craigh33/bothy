package tui

import (
	"fmt"
	"strings"

	"github.com/mattn/go-runewidth"
)

func (d *frame) drawPicker() {
	d.navigation()
	back := "Esc Back"
	if d.state.Path == "" {
		back = "Esc Quit"
	}
	if len(d.choices) == 0 {
		d.printAt(2, 3, d.base, "No saved workspaces")
		d.printAt(2, 5, d.dim, "Press : to open or create a project.")
		d.keys(1, d.height-1, ": Commands", back)
	} else {
		d.workspaceList()
		d.printAt(1, d.height-2, d.dim, middle(d.choices[d.cursor].Path, d.width-2))
		if d.width < wideScreen {
			d.keys(1, d.height-1, "↑↓ Move", "Enter Open", ": Tools", back)
		} else {
			d.keys(1, d.height-1, "↑↓ Move", "Enter Open", back)
		}
	}
	if d.incomplete {
		d.printAt(1, d.height-3, d.warn, "Unreadable files. Check bothy list.")
	}
	if d.message != "" {
		d.printAt(1, d.height-2, d.warn, runewidth.FillRight(middle(d.message, d.width-2), d.width-2))
	}
}

func (d *frame) workspaceList() {
	const reserved = 9
	const left = 4
	const compact = 19
	// Include the gaps around State, Runtime and ID, plus the frame and cursor.
	const fixedColumns = 49
	room := d.height - reserved
	d.box(
		0,
		2,
		d.width,
		room+3,
		fmt.Sprintf("Workspaces · %d", len(d.choices)),
		fmt.Sprintf("%d/%d", d.cursor+1, len(d.choices)),
	)
	nameWidth := d.width - compact
	if d.width >= wideScreen {
		nameWidth = (d.width-fixedColumns)/2 + 2
	}
	line := func(name, phase, runtime, namespace, cluster string) string {
		name = runewidth.FillRight(middle(name, nameWidth), nameWidth)
		if d.width < wideScreen {
			return name + "  " + phase
		}
		cluster = middle(cluster, d.width-fixedColumns-nameWidth)
		return fmt.Sprintf("%s  %-11.11s  %-12.12s  %-12.12s  %s", name, phase, runtime, namespace, cluster)
	}
	d.printAt(left, 3, d.dim, line("WORKSPACE", "STATE", "RUNTIME", "ID", "CLUSTER"))
	start := max(0, min(d.cursor-room/2, len(d.choices)-room))
	for i := start; i < min(len(d.choices), start+room); i++ {
		s := d.choices[i]
		d.row(
			2,
			left+i-start,
			d.width-left,
			i == d.cursor,
			line(s.String(), s.Phase, s.Runtime, strings.TrimPrefix(s.Namespace, "bothy-"), s.Cluster),
		)
	}
}

func (d *frame) drawHelp() {
	d.printAt(1, 0, d.accent, "Shortcuts   ·   Esc Back   q Quit")
	for i, line := range []string{
		"F1 Workspace   F2 Library   F3 Console",
		"↑↓ j/k Select    ← → Tab View   1 Overview",
		"2 l Logs     v Previous     L Follow logs",
		"3 e Events   E Warnings     4 m Metrics",
		"5 g Grafana  o Preview      w Library",
		"PgUp/PgDn Scroll      Home/End First/last",
		"/ Filter     Esc Clear      Space Pause",
		"a Actions    t Switches     : Commands",
		"s Shell      d Database     r Restart",
		"b Local      p Published    u Default",
	} {
		d.printAt(1, i+1, d.base, line)
	}
}
