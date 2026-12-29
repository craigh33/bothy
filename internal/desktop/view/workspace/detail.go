//go:build desktop

package workspace

import (
	"fmt"
	"image"
	"image/color"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

type detailPanel struct {
	owner         string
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
	d.selected = ui.Clipped("")
	d.selected.TextStyle.Bold = true
	p.actions = ui.Button("Actions", theme.MenuDropDownIcon(), d.serviceMenu)
	p.link = ui.Button("Open Grafana", theme.NavigateNextIcon(), func() {
		if g := d.model.Snapshot.Grafana; g != nil {
			d.browse(g.URL)
		}
	})
	p.filter = widget.NewEntry()
	p.filter.SetPlaceHolder("Filter output")
	p.filter.OnChanged = func(string) { d.refreshLines() }
	copyButton := ui.Button("", theme.ContentCopyIcon(), d.copyDetails)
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
	p.list = ui.OutputList(&p.lines, false)
	p.list.OnSelected = func(i int) {
		p.list.UnselectAll()
		if i >= 0 && i < len(p.lines) {
			ui.Transcript(d.window, "Details", p.lines[i])
		}
	}
	p.empty = ui.Clipped("")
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
	if p.owner != m.Current.Owner || d.selected.Text != m.Selected {
		p.owner = m.Current.Owner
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
	if history := m.Samples(); len(history) > 0 {
		const mebibyte = 1 << 20
		var cpu, ram []float64
		for _, point := range history {
			cpu = append(cpu, point.CPU)
			ram = append(ram, float64(point.Memory)/mebibyte)
		}
		p.graphs.Objects = []fyne.CanvasObject{
			plot("CPU", cpu, "mCPU", theme.ColorNamePrimary),
			plot("Memory", ram, "MiB", ui.ColorNameInfo),
		}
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

func plot(label string, points []float64, unit string, role fyne.ThemeColorName) fyne.CanvasObject {
	peak := max(1, slices.Max(points))
	chart := canvas.NewRaster(func(w, h int) image.Image {
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		ink := theme.Color(role)
		const alpha = 48
		fill, _ := color.NRGBAModel.Convert(ink).(color.NRGBA)
		fill.A = alpha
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
	title := ui.Clipped(fmt.Sprintf("%s    %.1f %s", label, points[len(points)-1], unit))
	return container.NewVBox(title, chart)
}
