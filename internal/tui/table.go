package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"

	"github.com/craigh33/bothy/internal/workspace/status"
)

type serviceColumn struct {
	label string
	width int
}

const (
	serviceHeading  = "SERVICE"
	healthHeading   = "STATE"
	completedStatus = "Completed"
	readyHeading    = "READY"
	portHeading     = "PORT"
	cpuHeading      = "CPU m"
	memoryHeading   = "RAM MiB"
	restartHeading  = "RESTARTS"
	sourceHeading   = "SOURCE"
	nextHeading     = "NEXT START"
	bytesPerMiB     = 1 << 20
	bullet          = "● "
)

func (d *frame) columns(width int) []serviceColumn {
	const extra = 90
	const medium = 58
	const roomy = 104
	columns := []serviceColumn{{serviceHeading, 0}, {healthHeading, 16}, {readyHeading, 6}}
	switch {
	case width < medium:
		columns[1].width = 14
	case d.view == metrics:
		columns = append(columns, serviceColumn{cpuHeading, 8}, serviceColumn{memoryHeading, 9})
	default:
		if width >= extra {
			columns = append(columns, serviceColumn{sourceHeading, 12})
		}
		columns = append(columns, serviceColumn{portHeading, 10})
	}
	if width >= wideScreen {
		columns = append(columns, serviceColumn{restartHeading, 9})
	}
	if width >= roomy {
		columns = append(columns, serviceColumn{nextHeading, 10})
	}
	available := width - 2
	for _, c := range columns[1:] {
		available -= c.width + 2
	}
	columns[0].width = available
	return columns
}

func (d *frame) live(row status.Service) (string, tcell.Style) {
	if row.Status == readyStatus || row.Status == completedStatus {
		return bullet + row.Status, d.good
	}
	if row.Status == "Stopped" {
		return "○ " + row.Status, d.dim
	}
	return "! " + row.Status, d.warn
}

func ports(values []string) string {
	var entries []string
	for _, port := range values {
		entries = append(entries, ":"+strings.TrimPrefix(port, "127.0.0.1:"))
	}
	return strings.Join(entries, ", ")
}

func (d *frame) serviceValue(row status.Service, label string) (string, tcell.Style) {
	switch label {
	case serviceHeading:
		return row.Name, d.base
	case healthHeading:
		return d.live(row)
	case readyHeading:
		return fmt.Sprintf("%d/%d", row.Ready, row.Desired), d.base
	case sourceHeading:
		return row.Source, d.base
	case restartHeading:
		return strconv.Itoa(row.Restarts), d.base
	case portHeading:
		if len(row.Ports) > 0 {
			return ports(row.Ports), d.accent
		}
	case cpuHeading:
		if row.Usage != nil {
			return fmt.Sprintf("%.1f", row.Usage.CPU), d.base
		}
	case memoryHeading:
		if row.Usage != nil {
			return fmt.Sprintf("%.1f", float64(row.Usage.Memory)/bytesPerMiB), d.base
		}
	case nextHeading:
		for _, choice := range d.selections {
			if choice.Name == row.Name && row.Source != addonSource {
				return switchValue(choice.Enabled), d.base
			}
		}
	}
	return "—", d.dim
}

func (d *frame) serviceTable(y int) int {
	const maxRows = 12
	const tableSpace = 8
	const compactSpace = 5
	title, note := d.inventory()
	room := max(1, min(maxRows, (d.height-y-tableSpace)/2))
	x := 1
	if d.height < fullRows {
		room = max(1, (d.height-y-compactSpace)/2)
	} else {
		d.box(0, y, d.width, min(max(1, len(d.rows)), room)+3, title, note)
		x++
		y++
	}
	width := d.width - 2*x
	cols := d.columns(width)
	col := x + 2
	for _, c := range cols {
		d.printAt(col, y, d.dim, c.label)
		col += c.width + 2
	}
	y++
	if len(d.rows) == 0 {
		text := "No deployments. Press t for switches."
		if d.updated.IsZero() {
			text = "Reading workspace…"
		}
		d.printAt(x, y, d.dim, text)
		y++
	}
	start := max(0, min(d.index-room/2, len(d.rows)-room))
	for i := start; i < min(len(d.rows), start+room); i++ {
		d.row(x, y, width, i == d.index, "")
		col = x + 2
		for _, c := range cols {
			value, style := d.serviceValue(d.rows[i], c.label)
			if i == d.index {
				style = d.focus
			}
			d.printAt(col, y, style, runewidth.Truncate(value, c.width, "…"))
			col += c.width + 2
		}
		y++
	}
	if d.height >= fullRows {
		y++
	}
	return y
}

func (d *frame) rail(y, width int) {
	title, note := d.inventory()
	height := d.height - y - 2
	d.box(0, y, width, height, title, note)
	const metadataRows = 3
	const indent = 4
	room := (height - metadataRows) / 2
	y += 2
	start := max(0, min(d.index-room/2, len(d.rows)-room))
	for i := start; i < min(len(d.rows), start+room); i++ {
		row := d.rows[i]
		selected := i == d.index
		label, style := d.live(row)
		nameWidth := (width - indent) / 2
		d.row(1, y, width-2, selected, middle(row.Name, nameWidth-1))
		if selected {
			d.printAt(1, y+1, d.focus, strings.Repeat(" ", width-2))
		}
		meta := row.Source
		if len(row.Ports) > 0 {
			meta += " · " + ports(row.Ports)
		}
		hint := d.dim
		if selected {
			style, hint = d.focus, d.focus
		}
		d.printAt(nameWidth+3, y, style, runewidth.Truncate(label, width-nameWidth-5, "…"))
		d.printAt(indent-1, y+1, hint, runewidth.Truncate(meta, width-indent-2, "…"))
		y += 2
	}
}
