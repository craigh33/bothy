//go:build desktop

package workspace

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

type servicePanel struct {
	owner                        string
	search                       *widget.Entry
	title, state, effect, status *widget.Label
	retry, find                  *ui.Action
}

func (d *dashboard) pendingChanges() fyne.CanvasObject {
	d.apply = ui.Button("", nil, d.model.Save)
	d.apply.Importance = widget.HighImportance
	d.discard = ui.Button(i18n.T("Discard"), nil, d.model.Discard)
	d.summary = ui.Clipped("")
	d.summary.TextStyle.Bold = true
	d.pending = container.NewBorder(nil, nil, nil, container.NewHBox(d.discard, d.apply), ui.Line(d.summary))
	d.pending.Hide()
	d.apply.Disable()
	d.discard.Disable()
	shortcut := &desktop.CustomShortcut{KeyName: fyne.KeyS, Modifier: fyne.KeyModifierShortcutDefault}
	d.window.Canvas().AddShortcut(shortcut, func(fyne.Shortcut) {
		if d.workspace.Visible() && d.pending.Visible() && !d.apply.Disabled() &&
			d.window.Canvas().Overlays().Top() == nil {
			d.model.Save()
		}
	})
	return d.pending
}

func (d *dashboard) servicesContent() fyne.CanvasObject {
	p := &d.services
	p.title = widget.NewLabelWithStyle(i18n.T("Services"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.title.SizeName = theme.SizeNameText
	p.search = widget.NewEntry()
	p.search.SetPlaceHolder(i18n.T("Search services"))
	p.search.Hide()
	p.search.OnChanged = func(string) { d.updateRows() }
	p.find = ui.Button("", ui.Glyph{Symbol: ui.SearchIcon}, nil)
	p.find.OnTapped = func() {
		if p.search.Visible() {
			p.search.Hide()
			p.search.SetText("")
			p.find.SetIcon(ui.Glyph{Symbol: ui.SearchIcon})
			return
		}
		p.search.Show()
		p.find.SetIcon(ui.Glyph{Symbol: "x"})
		d.window.Canvas().Focus(p.search)
	}
	p.status = ui.Clipped("")
	p.status.SizeName = theme.SizeNameCaptionText
	p.retry = ui.Button(i18n.T("Retry"), ui.Glyph{Symbol: "refresh"}, d.model.Refresh)
	p.retry.Hide()
	bar := container.NewBorder(nil, nil, ui.Line(p.title), container.NewHBox(p.retry, p.find), ui.Line(p.status))

	header := container.NewStack(canvas.NewRectangle(ui.Color(ui.ColorNameColumns)), p.headings())
	d.table = ui.ItemList(func() int { return len(d.rows) }, d.serviceItem)
	d.table.OnSelected = func(i int) {
		if i >= 0 && i < len(d.rows) && d.model.Busy == "" {
			d.model.Select(d.rows[i].Name, d.model.View)
		}
	}
	return ui.Surface(
		container.NewBorder(container.NewVBox(bar, p.search, header, widget.NewSeparator()), nil, nil, nil, d.table),
	)
}

type serviceLabels struct {
	name, source, health, ready *widget.Label
}

func (d *dashboard) serviceItem() (fyne.CanvasObject, func(int)) {
	labels := serviceLabels{name: ui.Clipped(""), source: ui.Clipped(""), health: ui.Clipped(""), ready: ui.Clipped("")}
	labels.name.TextStyle.Bold = true
	labels.source.Importance = widget.LowImportance
	restarts, ports, cpu, ram := ui.Clipped(""), ui.Clipped(""), ui.Clipped(""), ui.Clipped("")
	ports.TextStyle.Monospace = true
	ports.SizeName = ui.SizeNameTable
	for _, n := range []*widget.Label{labels.ready, cpu, ram} {
		n.Alignment = fyne.TextAlignTrailing
	}
	restarts.Alignment = fyne.TextAlignCenter
	open := ui.Button("", ui.Glyph{Symbol: ui.OpenIcon, Tone: theme.ColorNamePrimary}, nil)
	choice, bind := d.serviceChoice()
	icon := widget.NewIcon(nil)
	name := container.NewBorder(nil, nil, container.NewCenter(icon), nil, ui.Line(labels.name))
	marker := widget.NewIcon(nil)
	health := container.NewBorder(nil, nil, container.NewCenter(marker), nil, ui.Line(labels.health))
	body := container.New(columns{}, name, health, ui.Line(labels.source), ui.Line(labels.ready), ui.Line(restarts),
		container.NewBorder(nil, nil, nil, open, ui.Line(ports)), ui.Line(cpu), ui.Line(ram), choice)
	return body, func(i int) {
		row := d.rows[i]
		labels.update(row)
		icon.SetResource(serviceIcon(row))
		marker.SetResource(healthIcon(row))
		restarts.SetText("—")
		if row.Ready != "" {
			restarts.SetText(strconv.Itoa(row.Restarts))
		}
		ports.Importance = widget.LowImportance
		ports.SetText(cmp.Or(row.Ports, "—"))
		open.Hide()
		if row.Address != "" && !d.paused {
			ports.Importance = widget.SuccessImportance
			ports.SetText(strings.TrimPrefix(strings.TrimPrefix(row.Address, "http://"), "https://"))
			open.OnTapped = func() { d.browse(row.Address) }
			open.Show()
		}
		if d.model.HideMetrics || d.model.Snapshot.UsageErr != nil {
			row.CPU, row.Memory = "", ""
		}
		cpu.SetText(cmp.Or(row.CPU, "—"))
		ram.SetText(cmp.Or(row.Memory, "—"))
		bind(row)
	}
}

func serviceIcon(row viewmodel.Row) ui.Glyph {
	switch {
	case row.State == viewmodel.ReadOnly:
		return ui.Glyph{Symbol: "cluster", Tone: ui.ColorNameInfo}
	case row.Source == "add-on":
		if row.Name == "valkey" || row.Name == "redis" {
			return ui.Glyph{Symbol: "bolt", Tone: theme.ColorNameError}
		}
		return ui.Glyph{Symbol: "db", Tone: ui.ColorNameInfo}
	case row.State == viewmodel.NotRunning:
		return ui.Glyph{Symbol: "clock"}
	case row.Source == "local":
		return ui.Glyph{Symbol: "web", Tone: ui.ColorNameInfo}
	case row.Ports == "" && row.Address == "":
		return ui.Glyph{Symbol: "worker", Tone: ui.ColorNameInfo}
	default:
		return ui.Glyph{Symbol: "api", Tone: theme.ColorNamePrimary}
	}
}

func healthIcon(row viewmodel.Row) ui.Glyph {
	switch {
	case row.Stale || row.State == viewmodel.NotRunning || row.State == viewmodel.ReadOnly || row.State == viewmodel.Unknown:
		return ui.Glyph{Symbol: "minus"}
	case row.State == viewmodel.Ready:
		return ui.Glyph{Symbol: "check", Tone: theme.ColorNameSuccess}
	default:
		return ui.Glyph{Symbol: "warning", Tone: theme.ColorNameWarning}
	}
}

func (d *dashboard) serviceChoice() (fyne.CanvasObject, func(viewmodel.Row)) {
	toggle := newSwitch()
	reset := ui.Button("", theme.ContentUndoIcon(), nil)
	locked := ui.Clipped("—")
	locked.Alignment = fyne.TextAlignTrailing
	locked.SizeName = theme.SizeNameCaptionText
	edit := container.NewHBox(reset, toggle)
	choice := container.NewStack(ui.Line(locked), container.NewBorder(nil, nil, nil, edit))
	return choice, func(row viewmodel.Row) {
		if row.Pinned || row.Selection < 0 {
			edit.Hide()
			locked.Show()
			locked.SetText("—")
			if row.Pinned {
				locked.SetText(i18n.T("Pinned by dev"))
			}
			return
		}
		locked.Hide()
		edit.Show()
		toggle.bind(row, func() { d.model.Toggle(row.Selection) })
		reset.OnTapped = func() { d.model.Reset(row.Selection) }
		if row.Overridden && !row.Edited {
			reset.Show()
		} else {
			reset.Hide()
		}
		if d.model.Busy != "" {
			toggle.Disable()
			reset.Disable()
		} else {
			toggle.Enable()
			reset.Enable()
		}
		choice.Refresh()
	}
}

func (l serviceLabels) update(row viewmodel.Row) {
	l.name.SetText(row.Name)
	l.name.Importance = widget.MediumImportance
	if row.Edited {
		l.name.Importance = widget.WarningImportance
		l.name.SetText("• " + row.Name)
	}
	l.name.Refresh()
	source := row.Source
	if source == "none" {
		source = ""
	}
	l.source.SetText(i18n.T(source))
	switch {
	case row.Stale || row.State == viewmodel.NotRunning || row.State == viewmodel.Unknown || row.State == viewmodel.ReadOnly:
		l.health.Importance = widget.LowImportance
	case row.State == viewmodel.Ready:
		l.health.Importance = widget.SuccessImportance
	default:
		l.health.Importance = widget.WarningImportance
	}
	status := string(row.State)
	switch row.State {
	case viewmodel.Ready,
		viewmodel.NotRunning,
		viewmodel.Unknown,
		viewmodel.ReadOnly,
		"Starting",
		"PortOffline",
		"ScaledDown":
		status = i18n.T(status)
	}
	l.health.SetText(status)
	l.ready.SetText(cmp.Or(row.Ready, "—"))
}

func (d *dashboard) updateRows() {
	m, p := d.model, &d.services
	if p.owner != m.Current.Owner {
		p.owner = m.Current.Owner
		if p.search.Visible() {
			p.search.Hide()
			p.search.SetText("")
			p.find.SetIcon(ui.Glyph{Symbol: ui.SearchIcon})
		}
	}
	d.rows = viewmodel.Rows(m.Selection, m.Snapshot)
	if d.statusBar != nil {
		if m.Selection != nil && m.Selection.Changed() {
			d.statusBar.Hide()
		} else {
			d.statusBar.Show()
		}
	}
	hadChanges := d.pending.Visible()
	d.updateChanges()
	if hadChanges != d.pending.Visible() {
		d.workspace.Refresh()
	}
	if query := strings.ToLower(strings.TrimSpace(p.search.Text)); query != "" {
		d.rows = slices.DeleteFunc(
			d.rows,
			func(row viewmodel.Row) bool { return !strings.Contains(strings.ToLower(row.Name), query) },
		)
	}
	d.updateServiceStatus()
	d.table.Refresh()
	index := slices.IndexFunc(d.rows, func(r viewmodel.Row) bool { return r.Name == m.Selected })
	if index >= 0 {
		d.table.Select(index)
	} else {
		d.table.UnselectAll()
	}
}

func (d *dashboard) updateServiceStatus() {
	m, p := d.model, &d.services
	p.title.SetText(i18n.T("Services (%d)", len(d.rows)))
	p.status.Importance = widget.LowImportance
	p.state.SetText(i18n.T("Live"))
	p.retry.Hide()
	switch {
	case m.Snapshot.Err != nil || m.Snapshot.SelectionErr != nil || d.paused:
		p.state.SetText(i18n.T("Last known"))
		label := i18n.T("Paused")
		if m.Snapshot.Err != nil || m.Snapshot.SelectionErr != nil {
			label = i18n.T("Stale")
			p.retry.Show()
			p.status.Importance = widget.WarningImportance
			if m.LastObserved.IsZero() {
				label = i18n.T("Unavailable")
			}
		}
		if !m.LastObserved.IsZero() {
			label += " · " + i18n.Time(m.LastObserved)
		}
		p.status.SetText(label)
	case m.ReloadPending:
		p.status.SetText(i18n.T("Reload pending"))
	case len(d.rows) == 0 && p.search.Text != "":
		p.status.SetText(i18n.T("No matches"))
	default:
		ready := 0
		for _, r := range d.rows {
			if r.State == viewmodel.Ready {
				ready++
			}
		}
		p.status.SetText(i18n.T("%d/%d ready", ready, len(d.rows)))
	}
}

func (d *dashboard) updateChanges() {
	m := d.model
	if m.Selection != nil && m.Selection.Watching() {
		d.services.effect.SetText(i18n.T("On save"))
		d.apply.SetText(i18n.T("Save & reload"))
	} else {
		d.services.effect.SetText(i18n.T("Next start"))
		d.apply.SetText(i18n.T("Save for next start"))
	}
	if m.Selection == nil || !m.Selection.Changed() {
		d.apply.Disable()
		d.discard.Disable()
		d.pending.Hide()
		return
	}
	var edits []string
	for _, row := range d.rows {
		if !row.Edited {
			continue
		}
		switch {
		case row.Enabled == row.Saved:
			edits = append(edits, i18n.T("%s · Default", row.Name))
		case row.Enabled:
			edits = append(edits, i18n.T("%s Off → On", row.Name))
		default:
			edits = append(edits, i18n.T("%s On → Off", row.Name))
		}
	}
	text := i18n.N("%d change", "%d changes", len(edits)) + " · " + strings.Join(edits, ", ")
	if m.Busy != "" {
		d.discard.Disable()
		d.apply.Disable()
	} else {
		d.discard.Enable()
		if m.Selection.HasEnabled() {
			d.apply.Enable()
		} else {
			d.apply.Disable()
			text = i18n.T("Keep at least one project enabled.")
		}
	}
	d.summary.SetText(text)
	d.pending.Show()
}
