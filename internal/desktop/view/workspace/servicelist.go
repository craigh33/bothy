//go:build desktop

package workspace

import (
	"slices"
	"strings"

	"fyne.io/fyne/v2"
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
	retry, find                  *widget.Button
}

func (d *dashboard) pendingChanges() fyne.CanvasObject {
	d.apply = widget.NewButton("", d.model.Save)
	d.apply.Importance = widget.HighImportance
	d.discard = ui.Button(i18n.T("Discard"), nil, d.model.Discard)
	d.summary = ui.Clipped("")
	d.summary.TextStyle.Bold = true
	d.pending = container.NewBorder(nil, nil, nil, container.NewHBox(d.discard, d.apply), d.summary)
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
	p.title.SizeName = theme.SizeNameSubHeadingText
	p.search = widget.NewEntry()
	p.search.SetPlaceHolder(i18n.T("Search services"))
	p.search.Hide()
	p.search.OnChanged = func(string) { d.updateRows() }
	p.find = ui.Button("", theme.SearchIcon(), nil)
	p.find.OnTapped = func() {
		if p.search.Visible() {
			p.search.Hide()
			p.search.SetText("")
			p.find.SetIcon(theme.SearchIcon())
			return
		}
		p.search.Show()
		p.find.SetIcon(theme.CancelIcon())
		d.window.Canvas().Focus(p.search)
	}
	p.status = ui.Clipped("")
	p.status.SizeName = theme.SizeNameCaptionText
	p.retry = ui.Button(i18n.T("Retry"), theme.ViewRefreshIcon(), d.model.Refresh)
	p.retry.Hide()
	bar := container.NewBorder(nil, nil, p.title, container.NewHBox(p.retry, p.find), p.status)

	p.state, p.effect = ui.Clipped(i18n.T("Live")), ui.Clipped(i18n.T("Next start"))
	p.effect.Alignment = fyne.TextAlignCenter
	name := ui.Clipped(i18n.T("Service"))
	for _, l := range []*widget.Label{name, p.state, p.effect} {
		l.SizeName = theme.SizeNameCaptionText
		l.Importance = widget.LowImportance
		l.TextStyle.Bold = true
	}
	const columns = 3
	header := container.NewGridWithColumns(columns, name, p.state, p.effect)
	d.table = ui.ItemList(func() int { return len(d.rows) }, d.serviceItem)
	d.table.OnSelected = func(i int) {
		if i >= 0 && i < len(d.rows) && d.model.Busy == "" {
			d.model.Select(d.rows[i].Name, d.model.View)
		}
	}
	return surface(
		container.NewBorder(container.NewVBox(bar, p.search, header, widget.NewSeparator()), nil, nil, nil, d.table),
	)
}

type serviceLabels struct {
	name, source, health, ready *widget.Label
}

func (d *dashboard) serviceItem() (fyne.CanvasObject, func(int)) {
	labels := serviceLabels{name: ui.Clipped(""), source: ui.Clipped(""), health: ui.Clipped(""), ready: ui.Clipped("")}
	labels.name.TextStyle.Bold = true
	for _, sub := range []*widget.Label{labels.source, labels.ready} {
		sub.SizeName = theme.SizeNameCaptionText
		sub.Importance = widget.LowImportance
	}
	check := widget.NewCheck(i18n.T("Off"), nil)
	reset := ui.Button(i18n.T("Default"), theme.ContentUndoIcon(), nil)
	locked := ui.Clipped("")
	locked.Alignment = fyne.TextAlignCenter
	locked.SizeName = theme.SizeNameCaptionText
	choice := container.NewStack(locked, container.NewCenter(container.NewVBox(check, reset)))
	const columns = 3
	body := container.NewGridWithColumns(
		columns,
		container.NewVBox(labels.name, labels.source),
		container.NewVBox(labels.health, labels.ready),
		choice,
	)
	return body, func(i int) {
		defer choice.Refresh()
		row := d.rows[i]
		labels.update(row)

		if row.Pinned || row.Selection < 0 {
			check.Hide()
			reset.Hide()
			locked.Show()
			locked.SetText("—")
			if row.Pinned {
				locked.SetText(i18n.T("Pinned by dev"))
			}
			return
		}
		locked.Hide()
		check.Show()
		check.OnChanged = nil
		check.SetChecked(row.Enabled)
		check.SetText(i18n.T("Off"))
		if row.Enabled {
			check.SetText(i18n.T("On"))
		}
		check.OnChanged = func(bool) { d.model.Toggle(row.Selection) }
		reset.OnTapped = func() { d.model.Reset(row.Selection) }
		if row.Overridden && !row.Edited {
			reset.Show()
		} else {
			reset.Hide()
		}
		if d.model.Busy != "" {
			check.Disable()
			reset.Disable()
		} else {
			check.Enable()
			reset.Enable()
		}
	}
}

func (l serviceLabels) update(row viewmodel.Row) {
	l.name.SetText(row.Name)
	details := []string{}
	if row.Edited {
		details = append(details, i18n.T("Edited"))
	}
	if row.Source != "" && row.Source != "none" {
		details = append(details, i18n.T(row.Source))
	}
	if row.Ports != "" {
		details = append(details, row.Ports)
	}
	l.source.SetText(strings.Join(details, " · "))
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
	l.ready.SetText(row.Ready)
}

func (d *dashboard) updateRows() {
	m, p := d.model, &d.services
	if p.owner != m.Current.Owner {
		p.owner = m.Current.Owner
		if p.search.Visible() {
			p.search.Hide()
			p.search.SetText("")
			p.find.SetIcon(theme.SearchIcon())
		}
	}
	d.rows = viewmodel.Rows(m.Selection, m.Snapshot)
	hadChanges := d.pending.Visible()
	d.updateChanges()
	if hadChanges != d.pending.Visible() {
		d.workspace.Refresh()
	}
	if query := strings.ToLower(strings.TrimSpace(p.search.Text)); query != "" {
		d.rows = slices.DeleteFunc(d.rows, func(row viewmodel.Row) bool { return !strings.Contains(row.Name, query) })
	}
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
		p.status.SetText("")
	}
	d.table.Refresh()
	index := slices.IndexFunc(d.rows, func(r viewmodel.Row) bool { return r.Name == m.Selected })
	if index >= 0 {
		d.table.Select(index)
	} else {
		d.table.UnselectAll()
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
