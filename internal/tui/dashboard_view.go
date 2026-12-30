package tui

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"

	"github.com/craigh33/bothy/internal/tui/detail"
)

func (d *dashboard) draw(screen tcell.Screen) {
	defer screen.Show()
	width, height := screen.Size()
	f := frame{dashboard: d, screen: screen, width: width, height: height}
	f.palette()
	screen.Fill(' ', f.base)
	switch {
	case tooSmall(width, height):
		f.printAt(0, 0, f.warn, "Bothy · resize to 44×12 or press q")
	case d.tools != nil:
		f.drawTools()
	case d.actions != nil:
		f.drawActions()
	case d.actionError != "":
		f.printAt(1, 0, f.warn, "Workspace action failed")
		for i, line := range strings.Split(runewidth.Wrap(d.actionError, width-2), "\n") {
			if i >= height-4 {
				break
			}
			f.printAt(1, i+2, f.base, line)
		}
		f.printAt(1, height-1, f.accent, "Esc back   q quit")
	case d.help:
		f.drawHelp()
	case d.picker:
		f.drawPicker()
	case d.editor != nil:
		f.drawEditor()
	case d.state.Namespace == "" && d.state.Phase == "" && d.err == nil:
		f.navigation()
		f.printAt(1, 2, f.accent, middle(d.state.String(), width-2))
		f.printAt(1, 3, f.base.Bold(true), "Not started. Press a to start or watch.")
		f.printAt(1, 5, f.dim, runewidth.Truncate(d.serviceSummary, width-2, "…"))
		f.printAt(1, height-2, f.dim, d.message)
		f.footer()
	default:
		f.drawWorkspace()
	}
	if d.busy != "" && !tooSmall(width, height) {
		f.printAt(0, height-1, f.focus, " "+d.busy+"  q close UI"+strings.Repeat(" ", width))
	}
}

func (d *frame) visibleLines(width int) []string {
	lines := d.lines
	if d.view == metrics && len(d.rows) > 0 {
		row := d.rows[d.index]
		lines = detail.Metrics(row, d.history[row.Name], width)
	}
	if d.detailErr != nil {
		lines = []string{d.detailErr.Error()}
	}
	if d.err != nil {
		lines = []string{"Refresh failed. Retrying…", d.err.Error()}
	}
	if len(lines) == 0 && d.updated.IsZero() {
		lines = []string{"Loading…"}
	}
	filter := strings.ToLower(d.filter)
	var visible []string
	for _, line := range lines {
		if d.err == nil && d.detailErr == nil && filter != "" && !strings.Contains(strings.ToLower(line), filter) {
			continue
		}
		if runewidth.StringWidth(line) > width {
			visible = append(visible, strings.Split(runewidth.Wrap(line, width), "\n")...)
		} else {
			visible = append(visible, line)
		}
	}
	if len(visible) == 0 && filter == "" {
		return []string{"No output yet."}
	}
	if len(visible) == 0 {
		visible = []string{"No matching entries."}
	}
	return visible
}
