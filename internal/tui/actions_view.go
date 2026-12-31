package tui

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/mattn/go-runewidth"
)

const (
	actionKeys     = "sxrc"
	firstActionRow = 4
)

func (d *frame) drawActions() {
	a := d.actions
	d.drawActionTarget()
	keys := "↑↓ j/k  Enter select  y confirm  Esc back"
	if a.confirm {
		d.drawActionConfirmation()
		keys = "y confirm   Esc back"
	} else {
		const spaciousRows = 16
		step := 1
		if d.height >= spaciousRows {
			step = 2
		}
		for i, key := range actionKeys {
			d.drawAction(key, firstActionRow+i*step)
		}
		if d.width >= wideScreen {
			keys = "↑↓ or j/k move   Shortcut or Enter select   y confirm   Esc back"
		}
	}
	if a.problem != "" {
		first, rest, _ := strings.Cut(runewidth.Wrap(a.problem, d.width-2), "\n")
		d.printAt(1, d.height-3, d.warn, first)
		d.printAt(1, d.height-2, d.warn, runewidth.Truncate(rest, d.width-2, "…"))
	} else if a.available('c') && (!a.confirm || a.selected == 'c' && !a.watching()) {
		d.printAt(1, d.height-3, d.dim, "Config watch runs after you close the UI.")
		d.printAt(1, d.height-2, d.dim, "Disable it with c or stop with x.")
	}
	d.printAt(1, d.height-1, d.accent, keys)
}

func (d *frame) drawActionTarget() {
	state := d.actions.state
	if state.Name == "" {
		state.Name = d.state.Name
	}
	const title, margins = "BOTHY / Workspace actions", 4
	d.printAt(1, 0, d.accent, title)
	phase := strings.ToUpper(cmp.Or(state.Phase, "not started"))
	phase = runewidth.Truncate(phase, d.width-len(title)-margins, "…")
	d.printAt(d.width-1-runewidth.StringWidth(phase), 0, d.dim, phase)
	target := cmp.Or(state.Runtime, "Automatic runtime")
	if state.Cluster != "" {
		target += "  ·  " + state.Cluster
	}
	// Preserve environment names and cluster suffixes on narrow terminals.
	width := d.width - 2
	for i, text := range []string{state.String(), target} {
		if n := runewidth.StringWidth(text); n > width {
			cut := width / 2
			text = runewidth.Truncate(text, cut, "") + runewidth.TruncateLeft(text, n-width+cut+1, "…")
		}
		d.printAt(1, i+1, d.base, text)
	}
}

func (a *actionPanel) actionText(key rune) (string, string) {
	switch key {
	case 's':
		return "Start", "Run the workspace with bothy up."
	case 'x':
		return "Stop", "Stop all services in this workspace."
	case 'r':
		detail := "Stop services, then start them again."
		switch {
		case a.watching():
			detail = "Stop services and resume config watch."
		case a.state.Phase == watchingPhase:
			detail = "Stop services, then resume bothy dev."
		}
		return "Restart", detail
	case 'c':
		if a.watching() {
			return "Disable config watch", "Return to bothy up without watching files."
		}
		return "Enable config watch", "Reload on config and service changes."
	}
	return "", ""
}

func (d *frame) drawAction(key rune, y int) {
	a := d.actions
	label, detail := a.actionText(key)
	mark, style := " ", d.base
	if d.width < wideScreen {
		detail = ""
	}
	if !a.available(key) {
		detail, style = "Unavailable", d.dim
	}
	if a.selected == key {
		mark, style = "›", d.focus
	}
	line := fmt.Sprintf("%s %c %-22s  %s", mark, key, label, detail)
	d.printAt(1, y, style, runewidth.FillRight(line, d.width-2))
}

func (d *frame) drawActionConfirmation() {
	const warningRow = 7
	a := d.actions
	title, detail := a.actionText(a.selected)
	if a.selected != 'c' {
		title += " workspace"
	}
	d.printAt(1, firstActionRow, d.focus, title+"?")
	d.printAt(1, firstActionRow+1, d.base, detail)
	switch {
	case a.selected == 'c' && !a.watching():
		if a.state.Phase == watchingPhase {
			d.printAt(1, warningRow-1, d.warn, "Helm uninstall may delete chart data.")
		}
		d.printAt(1, warningRow, d.warn, "Only watch trusted config. Edits can")
		d.printAt(1, warningRow+1, d.warn, "run build commands and deploy code.")
	case a.selected == 'x' || a.selected == 'r' || a.selected == 'c':
		d.printAt(1, warningRow, d.warn, "Workspace Helm releases are uninstalled.")
		d.printAt(1, warningRow+1, d.warn, "Chart-managed data may be lost.")
	}
}
