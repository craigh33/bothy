package tui

import (
	"fmt"
	"math"
	"os"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"

	"github.com/craigh33/bothy/internal/workspace/status"
)

const (
	wideScreen      = 75
	bytesPerMiB     = 1 << 20
	firstServiceRow = 4
)

type frame struct {
	*dashboard

	screen                               tcell.Screen
	width, height                        int
	base, accent, good, warn, dim, focus tcell.Style
}

func (d *dashboard) draw(screen tcell.Screen) {
	screen.Clear()
	defer screen.Show()
	width, height := screen.Size()
	base := tcell.StyleDefault
	f := frame{
		dashboard: d, screen: screen, width: width, height: height,
		base:   base,
		accent: base.Foreground(tcell.ColorAqua).Bold(true),
		good:   base.Foreground(tcell.ColorGreen),
		warn:   base.Foreground(tcell.ColorOrange).Bold(true),
		dim:    base.Dim(true),
		focus:  base.Reverse(true).Bold(true),
	}
	if _, ok := os.LookupEnv("NO_COLOR"); ok || screen.Colors() == 0 {
		f.accent = base.Bold(true)
		f.good = base
		f.warn = base.Bold(true)
	}
	switch {
	case width < 44 || height < 12:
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
	case d.picker:
		f.drawPicker()
	case d.help:
		f.drawHelp()
	case d.editor != nil:
		f.drawEditor()
	case d.state.Namespace == "" && d.state.Phase == "" && d.err == nil:
		f.printAt(1, 0, f.accent, fmt.Sprintf("BOTHY   /   %s", d.state))
		f.printAt(1, 1, f.base, "Not started. Press a to start or watch.")
		f.printAt(1, 2, f.dim, runewidth.Truncate(d.serviceSummary, width-2, "…"))
		f.printAt(1, height-2, f.dim, d.message)
		f.printAt(1, height-1, f.accent, "a actions  t services  : tools  w   ?   q")
	default:
		f.drawHeader()
		if d.state.Phase == stoppedPhase && d.err == nil && d.view == overview {
			f.printAt(1, firstServiceRow, f.base, "Press a to start or watch this workspace.")
			f.printAt(1, height-2, f.dim, d.message)
			f.drawFooter()
			break
		}
		y := f.drawServices()
		y = f.drawTabs(y)
		f.drawDetails(y)
		f.drawFooter()
	}
	if d.busy != "" && width >= 44 && height >= 12 {
		f.printAt(0, height-1, f.focus, " "+d.busy+"  q close UI"+strings.Repeat(" ", width))
	}
}

// Write cells, never terminal escape sequences from pod logs or events.
func (d *frame) printAt(x, y int, style tcell.Style, text string) {
	for _, ch := range text {
		if !unicode.IsPrint(ch) {
			ch = ' '
		}
		n := runewidth.RuneWidth(ch)
		if n < 1 {
			continue
		}
		if x+n > d.width {
			return
		}
		d.screen.SetContent(x, y, ch, nil, style)
		x += n
	}
}

func (d *frame) drawPicker() {
	const reservedRows = 6
	d.printAt(1, 0, d.accent, "BOTHY   /   Workspaces")
	if d.incomplete {
		d.printAt(1, 1, d.warn, "Unreadable files. Run bothy list for details.")
	}
	d.printAt(1, 2, d.dim, "  PROJECT                 ID             STATE        RUNTIME")
	room := d.height - reservedRows
	start := max(0, d.cursor-room+1)
	for i := start; i < min(len(d.choices), start+room); i++ {
		s := d.choices[i]
		mark, st := " ", d.base
		if i == d.cursor {
			mark, st = "›", d.focus
		}
		d.printAt(
			1,
			3+i-start,
			st,
			fmt.Sprintf(
				"%s %-22.22s  %-12s   %-11s  %s",
				mark,
				s,
				strings.TrimPrefix(s.Namespace, "bothy-"),
				s.Phase,
				s.Runtime,
			),
		)
	}
	switch {
	case d.message != "":
		d.printAt(1, d.height-2, d.warn, d.message)
	case len(d.choices) > 0:
		d.printAt(1, d.height-2, d.dim, d.choices[d.cursor].Path)
	case !d.incomplete:
		d.printAt(1, firstServiceRow, d.base, "Press : to open or create a project.")
	}
	d.printAt(1, d.height-1, d.accent, "↑↓ select  Enter open  : tools  Esc back  q")
}

func (d *frame) drawHelp() {
	d.printAt(1, 0, d.accent, "BOTHY   /   Keyboard shortcuts")
	for i, line := range []string{
		"↑↓ j/k   Select service    t  Switches",
		"← → Tab  Change view       1  Overview",
		"l  Logs    v  Previous     L  Follow logs",
		"e  Events  E  Warnings     w  Workspaces",
		"m  Metrics   g Grafana     a  Actions",
		"o  Open team preview in browser",
		"/  Filter panel    Esc  Clear / overview",
		"PgUp PgDn  Scroll    Home End  First / last",
		"Space  Pause     :  Tools   q  Quit",
		"s  Shell   d  Database     r  Restart",
		"b  Local    p  Published    u  Default",
	} {
		if 1+i < d.height-1 {
			d.printAt(1, 1+i, d.base, line)
		}
	}
	d.printAt(1, d.height-1, d.dim, "Press any key to return")
}

func (d *frame) drawHeader() {
	const modeWidth = 16
	ready, restarts := 0, 0
	for _, r := range d.rows {
		if r.Status == readyStatus {
			ready++
		}
		restarts += r.Restarts
	}
	mode, modeStyle := "LIVE", d.good
	switch {
	case d.err != nil:
		mode, modeStyle = "STALE", d.warn
	case d.paused:
		mode, modeStyle = "PAUSED", d.warn
	case d.updated.IsZero():
		mode, modeStyle = "LOADING", d.dim
	case d.state.Phase == watchingPhase && d.state.WatchConfig:
		mode = "CONFIG WATCH"
	case d.state.Phase != runningPhase:
		mode, modeStyle = strings.ToUpper(d.state.Phase), d.warn
	}
	d.printAt(
		1,
		0,
		d.accent,
		runewidth.Truncate(
			fmt.Sprintf("BOTHY   /   %s   ·   %s   ·   %s", d.state, d.state.Runtime, d.state.Cluster),
			d.width-modeWidth,
			"…",
		),
	)
	d.printAt(d.width-len(mode)-2, 0, modeStyle, mode)
	d.printAt(1, 2, d.dim, runewidth.Truncate(d.serviceSummary, d.width-2, "…"))
	stamp := ""
	if !d.updated.IsZero() {
		stamp = "   ·   " + d.updated.Format("15:04:05")
	}
	d.printAt(
		1,
		1,
		d.base,
		fmt.Sprintf("%d/%d ready   ·   %d restarts%s   ·   %s", ready, len(d.rows), restarts, stamp, d.state.Namespace),
	)
}

func (d *frame) drawServices() int {
	const maxRows, reservedRows = 12, 7
	nrows := min(max(1, len(d.rows)), min(maxRows, max(2, (d.height-reservedRows)/2)))
	first := max(0, min(d.index-nrows/2, len(d.rows)-nrows))
	header := "   SERVICE           STATE                READY    SOURCE      RESTARTS   HOST PORTS"
	if d.view == metrics {
		header = "   SERVICE           STATE                READY    CPU (m)     RAM (MiB)"
	}
	if d.width < wideScreen {
		header = "   SERVICE         STATE             READY"
	}
	d.printAt(0, 3, d.dim, header)
	if len(d.rows) == 0 {
		msg := "No deployments. Press t for services."
		if d.updated.IsZero() {
			msg = "Reading workspace…"
		}
		d.printAt(1, firstServiceRow, d.base, msg)
	}
	for i := first; i < min(len(d.rows), first+nrows); i++ {
		r := d.rows[i]
		st, mark := d.base, " "
		if r.Status != readyStatus {
			st = d.warn
		}
		if d.index == i {
			st, mark = d.focus, "›"
		}
		count := fmt.Sprintf("%d/%d", r.Ready, r.Desired)
		line := fmt.Sprintf(" %s %-17.17s %-20.20s %-8s ", mark, r.Name, r.Status, count)
		switch {
		case d.width < wideScreen:
			line = fmt.Sprintf(" %s %-15.15s %-17.17s %s", mark, r.Name, r.Status, count)
		case d.view == metrics:
			if r.Usage == nil {
				line += "-           -"
			} else {
				line += fmt.Sprintf("%-11.1f %.1f", r.Usage.CPU, float64(r.Usage.Memory)/bytesPerMiB)
			}
		default:
			line += fmt.Sprintf("%-11s %-10d %s", r.Source, r.Restarts, strings.Join(r.Ports, ", "))
		}
		d.printAt(0, i-first+firstServiceRow, st, line)
	}
	return firstServiceRow + 1 + nrows
}

func (d *frame) drawTabs(y int) int {
	const tabSpacing = 4
	if d.width >= wideScreen {
		x := 1
		for i, label := range []string{"1 Overview", "2 Logs", "3 Events", "4 Metrics", "5 Grafana"} {
			style := d.dim
			if d.view == pane(i) || (d.view == previous && i == 1) || (d.view == warnings && i == 2) {
				style = d.accent
			}
			d.printAt(x, y, style, label)
			x += len(label) + tabSpacing
		}
		y++
	}
	title := d.view.String()
	if d.view != warnings && len(d.rows) > 0 {
		title += "   /   " + d.rows[d.index].Name
	}
	if d.filter != "" {
		title += "   /   " + d.filter
	}
	d.printAt(1, y, d.accent, title)
	y++
	return y
}

func (d *frame) metricLines() []string {
	const legendWidth = 25
	r := d.rows[d.index]
	u := r.Usage
	if u == nil {
		return []string{"Waiting for a sample from every current pod."}
	}
	h := d.history[r.Name]
	h = h[max(0, len(h)-d.width+legendWidth):]
	return []string{
		fmt.Sprintf("%.1f mCPU    %.1f MiB working set    %d pods", u.CPU, float64(u.Memory)/bytesPerMiB, len(r.Pods)),
		sparkline("CPU", h),
		sparkline("RAM", h),
	}
}

func sparkline(key string, history []status.Usage) string {
	var vals []float64
	peak := 0.0
	for _, point := range history {
		value := point.CPU
		if key == "RAM" {
			value = float64(point.Memory) / bytesPerMiB
		}
		vals = append(vals, value)
		peak = max(peak, value)
	}
	var bar strings.Builder
	levels := []rune("▁▂▃▄▅▆▇█")
	for _, v := range vals {
		level := 0
		if peak > 0 {
			level = int(math.Round(float64(len(levels)-1) * v / peak))
		}
		bar.WriteRune(levels[level])
	}
	return fmt.Sprintf("%s  %s   peak %.1f", key, bar.String(), peak)
}

func (d *frame) visibleLines() []string {
	lines := d.lines
	if d.view == metrics && len(d.rows) > 0 {
		lines = d.metricLines()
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
		if runewidth.StringWidth(line) > d.width-2 {
			visible = append(visible, strings.Split(runewidth.Wrap(line, d.width-2), "\n")...)
		} else {
			visible = append(visible, line)
		}
	}
	if len(visible) == 0 {
		visible = []string{"No matching entries."}
	}
	return visible
}

func (d *frame) drawDetails(y int) {
	visible := d.visibleLines()
	room := d.height - y - 2
	maxOffset := max(0, len(visible)-room)
	start := min(maxOffset, d.offset)
	if start < 0 {
		start = 0
		if d.view == logs || d.view == previous || d.view == events || d.view == warnings {
			start = maxOffset
		}
	}
	d.start = start
	for i := start; i < min(len(visible), start+room); i++ {
		style := d.base
		if d.err != nil || d.detailErr != nil || strings.Contains(visible[i], " Warning ") {
			style = d.warn
		}
		d.printAt(1, y+i-start, style, visible[i])
	}
	msg := d.message
	if msg == "" && maxOffset > 0 {
		msg = fmt.Sprintf("Lines %d–%d of %d    PgUp/PgDn scroll", start+1, start+room, len(visible))
	}
	d.printAt(1, d.height-2, d.dim, msg)
}

func (d *frame) drawFooter() {
	footer := "a actions  t services  : tools  w   ?   q"
	if d.width >= wideScreen {
		footer = "a actions  t services  : tools  w switch  Tab view  / filter  ? help  q"
	}
	if d.searching {
		footer = "Filter: " + d.filter + "▏"
	}
	if d.confirm != "" {
		footer = "Restart " + d.confirm + "?   y confirm   any other key cancels"
	}
	d.printAt(1, d.height-1, d.accent, footer)
}
