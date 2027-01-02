//go:build desktop

package workspace

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
)

const (
	colName = iota
	colHealth
	colSource
	colReady
	colRestarts
	colPorts
	colCPU
	colRAM
	colChoice
	fieldCount
)

// The same layout drives the fixed header and every recycled list row.
type columns struct{ header bool }

func (c columns) MinSize(_ []fyne.CanvasObject) fyne.Size {
	const minWidth = 28
	height := theme.IconInlineSize() + 2*ui.Inset
	if c.header {
		height = theme.Size(ui.SizeNameTable) + 2*ui.Gap + ui.Tight
	}
	return fyne.NewSize(minWidth*theme.TextSize(), height)
}

func (c columns) Layout(cells []fyne.CanvasObject, size fyne.Size) {
	const gutter = ui.Inset
	unit := theme.TextSize()
	width := max(0, size.Width-2*gutter)
	units := [fieldCount]float32{12, 10, 8, 7, 7, 13, 7, 8, 10}
	var total float32
	for _, u := range units {
		total += u
	}
	for _, id := range []int{colRAM, colCPU, colRestarts, colReady, colSource, colPorts} {
		if total*unit <= width {
			break
		}
		total -= units[id]
		units[id] = 0
	}
	left := float32(gutter)
	for i, obj := range cells {
		if units[i] == 0 {
			obj.Hide()
			continue
		}
		obj.Show()
		w := width * units[i] / total
		obj.Move(fyne.NewPos(left, 0))
		obj.Resize(fyne.NewSize(w, size.Height))
		left += w
	}
}

func (p *servicePanel) headings() *fyne.Container {
	labels := []string{"Service", "Live", "Source", "Replicas", "Restarts", "Host port", "CPU", "Memory", "Next start"}
	cells := make([]fyne.CanvasObject, len(labels))
	for i, name := range labels {
		l := ui.Clipped(i18n.T(name))
		l.SizeName = ui.SizeNameTable
		l.TextStyle.Bold = true
		l.Importance = widget.LowImportance
		switch i {
		case colRestarts:
			l.Alignment = fyne.TextAlignCenter
		case colReady, colCPU, colRAM, colChoice:
			l.Alignment = fyne.TextAlignTrailing
		}
		if i == colHealth {
			p.state = l
		}
		if i == colChoice {
			p.effect = l
		}
		cells[i] = ui.Line(l)
	}
	return container.New(columns{header: true}, cells...)
}
