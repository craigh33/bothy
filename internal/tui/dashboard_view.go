package tui

import (
	"fmt"
	"math"
	"os"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

func (d *dashboard) draw(screen tcell.Screen) {
	screen.Clear()
	defer screen.Show()
	width, height := screen.Size()
	base := tcell.StyleDefault
	accent := base.Foreground(tcell.ColorAqua).Bold(true)
	good := base.Foreground(tcell.ColorGreen)
	warn := base.Foreground(tcell.ColorOrange).Bold(true)
	dim := base.Dim(true)
	focus := base.Reverse(true).Bold(true)
	if _, ok := os.LookupEnv("NO_COLOR"); ok || screen.Colors() == 0 {
		accent = base.Bold(true)
		good = base
		warn = base.Bold(true)
	}
	// Write cells, never terminal escape sequences from pod logs or events.
	printAt := func(x, y int, style tcell.Style, text string) {
		for _, ch := range text {
			if !unicode.IsPrint(ch) {
				ch = ' '
			}
			n := runewidth.RuneWidth(ch)
			if n < 1 {
				continue
			}
			if x+n > width {
				return
			}
			screen.SetContent(x, y, ch, nil, style)
			x += n
		}
	}
	if width < 44 || height < 12 {
		printAt(0, 0, warn, "Bothy · resize to 44×12 or press q")
		return
	}
	if d.picker {
		printAt(1, 0, accent, "BOTHY   /   Workspaces")
		printAt(1, 2, dim, "  PROJECT                 ID             STATE        RUNTIME")
		start := max(0, d.cursor-height+7)
		for i := start; i < min(len(d.choices), start+height-6); i++ {
			s := d.choices[i]
			mark, st := " ", base
			if i == d.cursor {
				mark, st = "›", focus
			}
			printAt(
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
		if len(d.choices) == 0 {
			printAt(1, 4, base, "Run bothy up inside a project first.")
		} else {
			printAt(1, height-2, dim, d.choices[d.cursor].Path)
		}
		printAt(1, height-1, accent, "↑↓ select   Enter switch   Esc back   q quit")
		return
	}
	if d.help {
		printAt(1, 0, accent, "BOTHY   /   Keyboard shortcuts")
		for i, line := range []string{
			"↑↓ j/k   Select service    w  Workspaces",
			"← → Tab  Change view       1  Overview",
			"l  Logs    v  Previous     L  Follow logs",
			"e  Events  E  Workspace warnings",
			"m  CPU and memory          g  Grafana",
			"/  Filter panel    Esc  Clear / overview",
			"PgUp PgDn  Scroll     Home End  First / last",
			"Space  Pause / resume      q  Quit",
			"s  Shell   d  Database     r  Restart",
			"b  Build locally   p  Use published image",
		} {
			if 1+i < height-1 {
				printAt(1, 1+i, base, line)
			}
		}
		printAt(1, height-1, dim, "Press any key to return")
		return
	}
	ready, restarts := 0, 0
	for _, r := range d.rows {
		if r.Status == "Ready" {
			ready++
		}
		restarts += r.Restarts
	}
	mode, modeStyle := "LIVE", good
	switch {
	case d.err != nil:
		mode, modeStyle = "STALE", warn
	case d.paused:
		mode, modeStyle = "PAUSED", warn
	case d.updated.IsZero():
		mode, modeStyle = "LOADING", dim
	case d.state.Phase != "running" && d.state.Phase != "watching":
		mode, modeStyle = strings.ToUpper(d.state.Phase), warn
	}
	printAt(
		1,
		0,
		accent,
		runewidth.Truncate(
			fmt.Sprintf("BOTHY   /   %s   ·   %s   ·   %s", d.state, d.state.Runtime, d.state.Cluster),
			width-16,
			"…",
		),
	)
	printAt(width-len(mode)-2, 0, modeStyle, mode)
	stamp := ""
	if !d.updated.IsZero() {
		stamp = "   ·   " + d.updated.Format("15:04:05")
	}
	printAt(
		1,
		1,
		base,
		fmt.Sprintf("%d/%d ready   ·   %d restarts%s   ·   %s", ready, len(d.rows), restarts, stamp, d.state.Namespace),
	)
	nrows := min(max(1, len(d.rows)), min(12, max(2, (height-7)/2)))
	first := max(0, min(d.index-nrows/2, len(d.rows)-nrows))
	header := "   SERVICE           STATE                READY    SOURCE      RESTARTS   HOST PORTS"
	if d.view == metrics {
		header = "   SERVICE           STATE                READY    CPU (m)     RAM (MiB)"
	}
	if width < 75 {
		header = "   SERVICE         STATE             READY"
	}
	printAt(0, 3, dim, header)
	if len(d.rows) == 0 {
		msg := "No deployments. Run bothy up or press w."
		if d.updated.IsZero() {
			msg = "Reading workspace…"
		}
		printAt(1, 4, base, msg)
	}
	for i := first; i < min(len(d.rows), first+nrows); i++ {
		r := d.rows[i]
		st, mark := base, " "
		if r.Status != "Ready" {
			st = warn
		}
		if d.index == i {
			st, mark = focus, "›"
		}
		count := fmt.Sprintf("%d/%d", r.Ready, r.Desired)
		line := fmt.Sprintf(" %s %-17.17s %-20.20s %-8s ", mark, r.Name, r.Status, count)
		switch {
		case width < 75:
			line = fmt.Sprintf(" %s %-15.15s %-17.17s %s", mark, r.Name, r.Status, count)
		case d.view == metrics:
			if r.Usage == nil {
				line += "-           -"
			} else {
				line += fmt.Sprintf("%-11.1f %.1f", r.Usage.CPU, float64(r.Usage.Memory)/(1<<20))
			}
		default:
			line += fmt.Sprintf("%-11s %-10d %s", r.Source, r.Restarts, strings.Join(r.Ports, ", "))
		}
		printAt(0, i-first+4, st, line)
	}
	y := 5 + nrows
	if width >= 75 {
		x := 1
		for i, label := range []string{"1 Overview", "2 Logs", "3 Events", "4 Metrics", "5 Grafana"} {
			style := dim
			if d.view == pane(i) || (d.view == previous && i == 1) || (d.view == warnings && i == 2) {
				style = accent
			}
			printAt(x, y, style, label)
			x += len(label) + 4
		}
		y++
	}
	title := panes[d.view]
	if d.view != warnings && len(d.rows) > 0 {
		title += "   /   " + d.rows[d.index].Name
	}
	if d.filter != "" {
		title += "   /   " + d.filter
	}
	printAt(1, y, accent, title)
	y++
	lines := d.lines
	if d.view == metrics && len(d.rows) > 0 {
		r := d.rows[d.index]
		if u := r.Usage; u != nil {
			h := d.history[r.Name]
			lines = []string{
				fmt.Sprintf("%.1f mCPU    %.1f MiB working set    %d pods", u.CPU, float64(u.Memory)/(1<<20), len(r.Pods)),
			}
			for _, key := range []string{"CPU", "RAM"} {
				var vals []float64
				peak := 0.0
				for _, point := range h[max(0, len(h)-width+25):] {
					value := point.CPU
					if key == "RAM" {
						value = float64(point.Memory) / (1 << 20)
					}
					vals = append(vals, value)
					peak = max(peak, value)
				}
				var bar strings.Builder
				for _, v := range vals {
					level := 0
					if peak > 0 {
						level = int(math.Round(7 * v / peak))
					}
					bar.WriteRune([]rune("▁▂▃▄▅▆▇█")[level])
				}
				lines = append(lines, fmt.Sprintf("%s  %s   peak %.1f", key, bar.String(), peak))
			}
		} else {
			lines = []string{"Waiting for a sample from every current pod."}
		}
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
		if runewidth.StringWidth(line) > width-2 {
			visible = append(visible, strings.Split(runewidth.Wrap(line, width-2), "\n")...)
		} else {
			visible = append(visible, line)
		}
	}
	if len(visible) == 0 {
		visible = []string{"No matching entries."}
	}
	room := height - y - 2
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
		style := base
		if d.err != nil || d.detailErr != nil || strings.Contains(visible[i], " Warning ") {
			style = warn
		}
		printAt(1, y+i-start, style, visible[i])
	}
	msg := d.message
	if msg == "" && maxOffset > 0 {
		msg = fmt.Sprintf("Lines %d–%d of %d    PgUp/PgDn scroll", start+1, start+room, len(visible))
	}
	printAt(1, height-2, dim, msg)
	footer := "↑↓ select   ? help   w workspaces   q quit"
	if width >= 75 {
		footer = "↑↓ select   Tab view   / filter   Space pause   w switch   ? help   q quit"
	}
	if d.searching {
		footer = "Filter: " + d.filter + "▏"
	}
	if d.confirm != "" {
		footer = "Restart " + d.confirm + "?   y confirm   any other key cancels"
	}
	printAt(1, height-1, accent, footer)
}
