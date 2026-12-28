//go:build desktop

package view

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/viewmodel"
)

type detailPanel struct {
	filter        *widget.Entry
	list          *widget.List
	lines         []string
	actions, link *widget.Button
	tabs          []*widget.Button
	body, graphs  *fyne.Container
	empty         *widget.Label
}

func (d *dashboard) detailContent() fyne.CanvasObject {
	p := &d.details
	d.selected = clipped("")
	d.selected.TextStyle.Bold = true
	p.actions = button("Actions", theme.MenuDropDownIcon(), d.serviceMenu)
	p.link = button("Open Grafana", theme.NavigateNextIcon(), func() {
		if g := d.model.Snapshot.Grafana; g != nil {
			d.browse(g.URL)
		}
	})
	p.filter = widget.NewEntry()
	p.filter.SetPlaceHolder("Filter output")
	p.filter.OnChanged = func(string) { d.refreshLines() }
	copyButton := button("", theme.ContentCopyIcon(), d.copyDetails)
	bar := container.NewBorder(nil, nil, container.NewHBox(p.actions, p.link), copyButton,
		container.NewGridWithColumns(2, d.selected, p.filter))
	tabs := container.NewHBox()
	for _, v := range []struct {
		title string
		view  app.View
	}{
		{"Overview", app.Overview}, {"Logs", app.Logs}, {"Previous", app.Previous}, {"Events", app.Events}, {"Warnings", app.Warnings}, {"Metrics", app.Metrics}, {"Grafana", app.Grafana},
	} {
		b := widget.NewButton(v.title, func() { d.model.Select(d.model.Selected, v.view) })
		p.tabs = append(p.tabs, b)
		tabs.Add(b)
	}
	p.list = outputList(&p.lines, false)
	p.list.OnSelected = func(i int) {
		p.list.UnselectAll()
		if i >= 0 && i < len(p.lines) {
			d.transcript("Details", p.lines[i])
		}
	}
	p.empty = clipped("")
	p.empty.Alignment = fyne.TextAlignCenter
	p.graphs = container.NewGridWithColumns(2)
	p.graphs.Hide()
	p.link.Hide()
	p.body = container.NewBorder(
		container.NewVBox(tabs, bar, p.graphs), nil, nil, nil,
		container.NewStack(p.list, container.NewCenter(p.empty)),
	)
	return surface(p.body)
}

func (d *dashboard) updateDetails() {
	m, p := d.model, &d.details
	if d.selected.Text != m.Selected {
		d.selected.SetText(m.Selected)
		p.filter.SetText("")
		p.list.ScrollToTop()
	}
	for i, v := range []app.View{app.Overview, app.Logs, app.Previous, app.Events, app.Warnings, app.Metrics, app.Grafana} {
		b := p.tabs[i]
		importance := widget.LowImportance
		if v == m.View {
			importance = widget.HighImportance
		}
		if b.Importance != importance {
			b.Importance = importance
			b.Refresh()
			p.list.ScrollToTop()
		}
	}
	hadLink, hadGraphs := p.link.Visible(), p.graphs.Visible()
	if m.View == app.Grafana && m.Snapshot.Grafana != nil && m.Snapshot.Grafana.URL != "" {
		p.link.Show()
	} else {
		p.link.Hide()
	}
	if m.Selected == "" || m.Busy != "" {
		p.actions.Disable()
	} else {
		p.actions.Enable()
	}
	if history := m.History[m.Selected]; m.View == app.Metrics && len(history) > 0 {
		const mebibyte = 1 << 20
		var cpu, ram []float64
		for _, point := range history {
			cpu = append(cpu, point.CPU)
			ram = append(ram, float64(point.Memory)/mebibyte)
		}
		p.graphs.Objects = []fyne.CanvasObject{plot("CPU", cpu, "mCPU", mint), plot("Memory", ram, "MiB", amber)}
		p.graphs.Show()
		p.graphs.Refresh()
	} else {
		p.graphs.Hide()
	}
	if p.graphs.Visible() != hadGraphs || p.link.Visible() != hadLink {
		p.body.Refresh()
	}
	d.refreshLines()
}

func (d *dashboard) refreshLines() {
	p, m := &d.details, d.model
	p.lines = viewmodel.Details(m.Snapshot, m.Selected, m.View, p.filter.Text)
	if len(p.lines) == 0 {
		msg := "No output yet"
		switch {
		case p.filter.Text != "":
			msg = "No matching lines"
		case m.View == app.Overview:
			msg = "No live deployment for this service"
		case m.View == app.Previous:
			msg = "No previous container logs"
		case m.View == app.Warnings:
			msg = "No workspace warnings"
		}
		p.empty.SetText(msg)
		p.empty.Show()
	} else {
		p.empty.Hide()
	}
	p.list.Refresh()
}

func plot(label string, points []float64, unit string, ink shade) fyne.CanvasObject {
	peak := max(1, slices.Max(points))
	chart := canvas.NewRaster(func(w, h int) image.Image {
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		fill := color.NRGBA{111, 218, 185, 48}
		if ink == amber {
			fill = color.NRGBA{255, 187, 117, 48}
		}
		for x := range w {
			n := float64(x) * float64(len(points)-1) / float64(max(w-1, 1))
			left := int(n)
			y := points[left] + (points[min(left+1, len(points)-1)]-points[left])*(n-float64(left))
			top := max(0, h-2-int(y*float64(h-2)/peak))
			for i := top; i < h; i++ {
				if i < top+2 {
					im.Set(x, i, ink)
				} else {
					im.SetNRGBA(x, i, fill)
				}
			}
		}
		return im
	})
	const chartWidth, chartHeight = 90, 38
	chart.SetMinSize(fyne.NewSize(chartWidth, chartHeight))
	title := clipped(fmt.Sprintf("%s    %.1f %s", label, points[len(points)-1], unit))
	return container.NewVBox(title, chart)
}

const maxSingleLine = 4 << 10

func (d *dashboard) transcript(title, body string) {
	body = strings.ToValidUTF8(body, "�")
	lines := strings.Split(body, "\n")
	list := outputList(&lines, false)
	list.OnSelected = func(i int) {
		list.UnselectAll()
		if i >= 0 && i < len(lines) {
			if len(lines[i]) > maxSingleLine {
				dialog.ShowConfirm("Long line", "Copy the full line to the clipboard?", func(ok bool) {
					if ok {
						fyne.CurrentApp().Clipboard().SetContent(lines[i])
					}
				}, d.window)
				return
			}
			d.transcript("Output", lines[i])
		}
	}
	if len(lines) == 1 && len(body) <= maxSingleLine {
		l := widget.NewLabel(body)
		l.Selectable = true
		l.Wrapping = fyne.TextWrapBreak
		show := dialog.NewCustom(title, "Close", container.NewVScroll(l), d.window)
		const dialogWidth, dialogHeight = 640, 310
		show.Resize(fyne.NewSize(dialogWidth, dialogHeight))
		show.Show()
		return
	}
	copyButton := button(
		"Copy output",
		theme.ContentCopyIcon(),
		func() { fyne.CurrentApp().Clipboard().SetContent(body) },
	)
	show := dialog.NewCustom(
		title,
		"Close",
		container.NewBorder(container.NewHBox(layout.NewSpacer(), copyButton), nil, nil, nil, list),
		d.window,
	)
	const dialogWidth, dialogHeight = 740, 470
	show.Resize(fyne.NewSize(dialogWidth, dialogHeight))
	show.Show()
}

const logPreviewBytes = 512

func outputList(rows *[]string, selectable bool) *widget.List {
	list := widget.NewList(func() int { return len(*rows) }, func() fyne.CanvasObject {
		line := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
		line.Selectable = selectable
		line.SizeName = theme.SizeNameCaptionText
		line.Truncation = fyne.TextTruncateEllipsis
		return line
	}, func(i widget.ListItemID, item fyne.CanvasObject) {
		if line, ok := item.(*widget.Label); ok {
			// Fyne shapes the entire label before truncating to the viewport.
			// Keep full rows for the clipboard and bound only the preview.
			text := (*rows)[i]
			if len(text) > logPreviewBytes {
				text = strings.ToValidUTF8(text[:logPreviewBytes], "") + "…"
			}
			if line.Text != text {
				line.SetText(text)
			}
		}
	})
	list.HideSeparators = true
	return list
}
