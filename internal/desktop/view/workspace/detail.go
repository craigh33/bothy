//go:build desktop

package workspace

import (
	"fmt"
	"image"
	"image/color"
	"reflect"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

type outputScope struct {
	service string
	view    app.View
}

type reading struct {
	query    string
	position ui.LogPosition
}

type detailPanel struct {
	description         viewmodel.Overview
	offline             bool
	owner               string
	overview            *container.Scroll
	output              *ui.LogView
	shell, expand, find *ui.Action
	wrap                *widget.Check

	current outputScope
	saved   map[outputScope]reading
	filter  *widget.Entry

	actions, link, collapse, previous, clear *ui.Action
	tabs                                     map[app.View]*ui.Tab
	body, graphs, search                     *fyne.Container
	usage                                    *widget.Label
}

func (d *dashboard) detailContent() fyne.CanvasObject {
	p := &d.details
	p.saved = make(map[outputScope]reading)
	d.selected = ui.Clipped("")
	d.selected.TextStyle.Bold = true
	d.selected.SizeName = theme.SizeNameText
	p.actions = ui.Button(i18n.T("Actions"), ui.Glyph{Symbol: "down"}, d.serviceMenu)
	p.link = ui.Button("Grafana", ui.Glyph{Symbol: ui.OpenIcon}, func() {
		if g := d.model.Snapshot.Grafana; g != nil && g.URL != "" {
			d.browse(g.URL)
			return
		}
		d.model.Select(d.model.Selected, app.Grafana)
	})
	p.collapse = ui.Button("", theme.VisibilityOffIcon(), d.model.ToggleMetrics)
	p.filter = widget.NewEntry()
	p.filter.SetPlaceHolder(i18n.T("Filter output"))
	p.filter.OnChanged = func(query string) {
		d.refreshLines()
		if query == "" && d.model.View == app.Logs {
			p.output.List.ScrollToBottom()
		} else {
			p.output.List.ScrollToTop()
		}
	}
	p.clear = ui.Button("", theme.ContentClearIcon(), func() { p.filter.SetText("") })
	copyButton := ui.Button("", ui.Glyph{Symbol: ui.CopyIcon}, d.copyDetails)
	p.previous = ui.Button(i18n.T("Previous"), theme.HistoryIcon(), func() {
		view := app.Previous
		if d.model.View == app.Previous {
			view = app.Logs
		}
		d.model.Select(d.model.Selected, view)
	})
	p.wrap = widget.NewCheck(i18n.T("Wrap lines"), nil)
	p.wrap.Checked = true
	p.wrap.OnChanged = func(bool) {
		pos := p.output.Reading()
		d.refreshLines()
		p.output.Restore(pos)
	}
	p.search = container.NewBorder(nil, nil, p.previous, container.NewHBox(p.wrap, p.clear, copyButton), p.filter)
	p.shell = ui.Button(i18n.T("Shell"), ui.Glyph{Symbol: "console"}, func() { d.tools.Show(app.Shell) })
	p.expand = ui.Button("", ui.Glyph{Symbol: "expand"}, d.expandOutput)
	p.find = ui.Button("", ui.Glyph{Symbol: ui.SearchIcon}, func() {
		if p.search.Visible() {
			p.filter.SetText("")
			p.search.Hide()
			p.body.Refresh()
			return
		}
		p.search.Show()
		p.body.Refresh()
		d.window.Canvas().Focus(p.filter)
	})
	p.search.Hide()

	p.tabs = make(map[app.View]*ui.Tab)
	tabs := container.NewHBox()
	for _, v := range []struct {
		title string
		view  app.View
	}{{"Overview", app.Overview}, {"Logs", app.Logs}, {"Events", app.Events}} {
		b := ui.NewTab(i18n.T(v.title), "", func() { d.model.Select(d.model.Selected, v.view) })
		p.tabs[v.view] = b
		tabs.Add(b)
	}
	p.output = ui.NewLogView(func(line string) { ui.Transcript(d.window, d.selected.Text, line) })
	p.graphs = container.NewVBox()
	p.usage = ui.Clipped("")
	p.usage.SizeName = theme.SizeNameCaptionText
	p.usage.Importance = widget.LowImportance
	p.overview = container.NewVScroll(container.NewVBox())
	actions := container.NewHBox(p.find, p.link, p.shell, p.collapse, p.actions, p.expand)
	title := container.NewBorder(
		nil,
		nil,
		nil,
		actions,
		container.New(&headingLayout{name: d.selected}, ui.Line(d.selected), tabs),
	)
	p.body = container.NewBorder(
		container.NewVBox(title, widget.NewSeparator(), p.search),
		nil,
		nil,
		nil,
		container.NewStack(p.output.Content, p.overview),
	)
	return ui.Surface(p.body)
}

func (d *dashboard) expandOutput() {
	if d.model.Page != viewmodel.ConsolePage {
		d.model.Navigate(viewmodel.ConsolePage)
		return
	}
	d.panes.expanded = !d.panes.expanded
	d.body.Refresh()
	d.updateSources()
}

func (d *dashboard) updateDetails() {
	m, p := d.model, &d.details
	scope := outputScope{service: m.Selected, view: m.View}
	d.selected.SetText(m.Selected)
	switch m.View {
	case app.Logs, app.Overview, app.Events, app.Previous:
	case app.Metrics:
		scope.service = ""
		d.selected.SetText(i18n.T("Workspace metrics"))
	case app.Warnings:
		scope.service = ""
		d.selected.SetText(i18n.T("Workspace warnings"))
	case app.Grafana:
		d.selected.SetText("Grafana · " + m.Selected)
	}
	changed := p.current != scope || p.owner != m.Current.Owner
	pos := p.output.Reading()
	if changed {
		p.overview.ScrollToTop()
		if p.owner != m.Current.Owner {
			p.owner = m.Current.Owner
			clear(p.saved)
		} else if len(p.output.Raw) > 0 || p.filter.Text != p.saved[p.current].query {
			p.saved[p.current] = reading{query: p.filter.Text, position: pos}
		}
		p.current = scope
		p.filter.SetText(p.saved[scope].query)
	}
	if changed || len(p.output.Raw) == 0 {
		saved, ok := p.saved[scope]
		pos = ui.LogPosition{Bottom: m.View == app.Logs && p.filter.Text == ""}
		if ok && saved.query == p.filter.Text {
			pos = saved.position
		}
	}
	d.updateSources()
	d.updateCharts()
	d.refreshLines()
	p.body.Refresh()
	p.output.Restore(pos)
}

func (d *dashboard) updateSources() {
	m, p := d.model, &d.details
	active := m.View
	if active == app.Previous {
		active = app.Logs
	}
	external := m.Snapshot.ExternalOwner(m.Selected) != ""
	compose := m.Snapshot.State.Compose != nil
	for view, b := range p.tabs {
		if (external || compose) && view != app.Overview {
			b.Hide()
			continue
		}
		b.Show()
		b.SetSelected(view == active)
	}
	if m.View == app.Metrics || m.View == app.Warnings || external || compose {
		p.actions.Hide()
	} else {
		p.actions.Show()
		if m.Selected == "" || m.Busy != "" {
			p.actions.Disable()
		} else {
			p.actions.Enable()
		}
	}
	d.updateTools(!external && !compose && m.Snapshot.Selected >= 0 && m.View != app.Metrics && m.View != app.Warnings)
	d.updateSearch(active)
}
func (d *dashboard) updateTools(available bool) {
	m, p := d.model, &d.details
	if available && slices.ContainsFunc(m.Snapshot.Rows, func(svc status.Service) bool {
		return svc.Name == "lgtm" && svc.Source == "add-on"
	}) {
		p.link.Show()
	} else {
		p.link.Hide()
	}
	p.shell.Hide()
	p.expand.SetIcon(ui.Glyph{Symbol: "expand"})
	if m.Page == viewmodel.ConsolePage {
		if d.panes != nil && d.panes.expanded {
			p.expand.SetIcon(theme.ViewRestoreIcon())
		}
		if available && m.Busy == "" &&
			slices.ContainsFunc(m.ServiceActions(), func(t app.Tool) bool { return t.ID == app.Shell }) {
			p.shell.Show()
		}
	}
}

func (d *dashboard) updateSearch(active app.View) {
	m, p := d.model, &d.details
	if active == app.Logs {
		p.previous.Show()
		p.previous.Importance = widget.LowImportance
		if m.View == app.Previous {
			p.previous.Importance = widget.HighImportance
		}
		p.previous.Refresh()
	} else {
		p.previous.Hide()
	}
	p.find.Hide()
	switch {
	case active == app.Overview:
		p.search.Hide()
	case active == app.Logs || m.Page == viewmodel.ConsolePage || m.View == app.Metrics || m.View == app.Warnings:
		p.search.Show()
	default:
		p.find.Show()
		if p.filter.Text != "" {
			p.search.Show()
		}
	}
	if active == app.Warnings || m.Snapshot.State.Compose != nil || m.Snapshot.ExternalOwner(m.Selected) != "" {
		p.collapse.Hide()
	} else {
		p.collapse.Show()
		if m.HideMetrics {
			p.collapse.SetIcon(ui.Glyph{Symbol: "watch"})
		} else {
			p.collapse.SetIcon(theme.VisibilityOffIcon())
		}
	}
	if active == app.Logs || active == app.Events || active == app.Warnings {
		p.wrap.Show()
	} else {
		p.wrap.Hide()
	}
}

func (d *dashboard) updateCharts() {
	m, p := d.model, &d.details
	if d.panes != nil {
		defer func() { d.panes.measured = p.graphs.Visible() || p.usage.Visible() }()
	}
	history := m.Samples()
	if len(history) == 0 {
		p.graphs.Hide()
		p.usage.Hide()
		if m.ChartsVisible() && m.Snapshot.UsageErr != nil {
			p.usage.SetText(i18n.T("Metrics unavailable"))
			p.usage.Show()
		}
		return
	}
	const mebibyte = 1 << 20
	var cpu, ram []float64
	for _, point := range history {
		cpu = append(cpu, point.CPU)
		ram = append(ram, float64(point.Memory)/mebibyte)
	}
	p.graphs.Objects = []fyne.CanvasObject{
		plot("CPU", cpu, "mCPU", theme.ColorNamePrimary),
		plot(i18n.T("Memory"), ram, "MiB", ui.ColorNameInfo),
	}
	p.graphs.Show()
	samples := i18n.N("%d sample", "%d samples", len(history))
	p.usage.SetText(m.Selected + "  ·  " + samples + "  ·  " + i18n.Time(m.Snapshot.Updated))
	p.usage.Show()
}

func (d *dashboard) refreshLines() {
	p, m := &d.details, d.model
	if m.View == app.Overview {
		p.output.Content.Hide()
		info := m.Describe()
		if !reflect.DeepEqual(info, p.description) || p.offline != d.paused || m.Selected == "" {
			p.description, p.offline = info, d.paused
			p.overview.Content = d.overviewContent(info)
		}
		p.overview.Show()
		p.overview.Refresh()
		p.output.SetLines(nil, false)
		return
	}
	p.overview.Hide()
	p.output.Content.Show()
	records := viewmodel.Details(m.Snapshot, m.Selected, m.View, p.filter.Text)
	p.output.SetLines(records, p.wrap.Visible() && p.wrap.Checked)
	if p.filter.Text == "" {
		p.clear.Hide()
	} else {
		p.clear.Show()
	}
	if len(p.output.Lines) == 0 {
		msg := "No output yet"
		switch {
		case m.Snapshot.State.Compose != nil:
			msg = "Unavailable for Compose"
		case p.filter.Text != "":
			msg = "No matching lines"
		case m.View == app.Overview:
			msg = "No live deployment for this service"
		case m.View == app.Previous:
			msg = "No previous container logs"
		case m.View == app.Warnings:
			msg = "No workspace warnings"
		}
		p.output.Empty.SetText(i18n.T(msg))
		p.output.Empty.Show()
	} else {
		p.output.Empty.Hide()
	}
}

func plot(label string, points []float64, unit string, role fyne.ThemeColorName) fyne.CanvasObject {
	peak := slices.Max(points)
	scale := max(1, peak)
	chart := canvas.NewRaster(func(w, h int) image.Image {
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		ink := theme.Color(role)
		const alpha = 40
		fill, _ := color.NRGBAModel.Convert(ink).(color.NRGBA)
		fill.A = alpha
		for x := range w {
			n := float64(x) * float64(len(points)-1) / float64(max(w-1, 1))
			left := int(n)
			y := points[left] + (points[min(left+1, len(points)-1)]-points[left])*(n-float64(left))
			top := max(0, h-2-int(y*float64(h-2)/scale))
			for i := top; i < h; i++ {
				if i < top+2 {
					im.Set(x, i, ink)
				} else {
					fill.A = uint8(alpha * float64(h-i) / float64(max(1, h-top)))
					im.SetNRGBA(x, i, fill)
				}
			}
		}
		return im
	})
	const chartWidth, chartHeight = 90, 53
	chart.SetMinSize(fyne.NewSize(chartWidth, chartHeight))
	dot := canvas.NewRectangle(ui.Color(role))
	dot.CornerRadius = ui.Gap / 2
	dot.SetMinSize(fyne.NewSquareSize(ui.Gap))
	title := widget.NewLabelWithStyle(label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	value := ui.Clipped(fmt.Sprintf("%.0f %s", points[len(points)-1], unit))
	value.Alignment = fyne.TextAlignTrailing
	return container.NewVBox(
		container.NewBorder(nil, nil, container.NewHBox(container.NewCenter(dot), ui.Line(title)), nil, ui.Line(value)),
		chart,
	)
}
