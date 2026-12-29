//go:build desktop

package workspace

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

type servicePanel struct {
	owner                 string
	search                *widget.Entry
	state, effect, status *widget.Label
	retry, find           *widget.Button
}

func (d *dashboard) pendingChanges() fyne.CanvasObject {
	d.apply = widget.NewButton("", d.model.Save)
	d.apply.Importance = widget.HighImportance
	d.discard = ui.Button("Discard", nil, d.model.Discard)
	d.summary = ui.Clipped("")
	d.summary.TextStyle.Bold = true
	d.pending = container.NewBorder(nil, nil, nil, container.NewHBox(d.discard, d.apply), d.summary)
	d.pending.Hide()
	d.apply.Disable()
	d.discard.Disable()
	shortcut := &desktop.CustomShortcut{KeyName: fyne.KeyS, Modifier: fyne.KeyModifierShortcutDefault}
	d.window.Canvas().AddShortcut(shortcut, func(fyne.Shortcut) {
		if d.pending.Visible() && !d.apply.Disabled() && d.window.Canvas().Overlays().Top() == nil {
			d.model.Save()
		}
	})
	return d.pending
}

func (d *dashboard) servicesContent() fyne.CanvasObject {
	p := &d.services
	title := widget.NewLabelWithStyle("Services", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameSubHeadingText
	p.search = widget.NewEntry()
	p.search.SetPlaceHolder("Search services")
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
	p.retry = ui.Button("Retry", theme.ViewRefreshIcon(), d.model.Refresh)
	p.retry.Hide()
	bar := container.NewBorder(nil, nil, title, container.NewHBox(p.retry, p.find), p.status)

	p.state, p.effect = ui.Clipped("Live"), ui.Clipped("Next start")
	p.effect.Alignment = fyne.TextAlignCenter
	name := ui.Clipped("Service")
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
	check := widget.NewCheck("Off", nil)
	reset := ui.Button("Default", theme.ContentUndoIcon(), nil)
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
				locked.SetText("Pinned by dev")
			}
			return
		}
		locked.Hide()
		check.Show()
		check.OnChanged = nil
		check.SetChecked(row.Enabled)
		check.SetText("Off")
		if row.Enabled {
			check.SetText("On")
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
		details = append(details, "Edited")
	}
	if row.Source != "" && row.Source != "none" {
		details = append(details, row.Source)
	}
	if row.Ports != "" {
		details = append(details, row.Ports)
	}
	l.source.SetText(strings.Join(details, " · "))
	switch {
	case row.Stale || row.State == viewmodel.NotRunning || row.State == viewmodel.Unknown:
		l.health.Importance = widget.LowImportance
	case row.State == viewmodel.Ready:
		l.health.Importance = widget.SuccessImportance
	default:
		l.health.Importance = widget.WarningImportance
	}
	l.health.SetText(string(row.State))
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
	p.status.Importance = widget.LowImportance
	p.state.SetText("Live")
	p.retry.Hide()
	switch {
	case m.Snapshot.Err != nil || m.Snapshot.SelectionErr != nil || d.paused:
		p.state.SetText("Last known")
		label := "Paused"
		if m.Snapshot.Err != nil || m.Snapshot.SelectionErr != nil {
			label = "Stale"
			p.retry.Show()
			p.status.Importance = widget.WarningImportance
			if m.LastObserved.IsZero() {
				label = "Unavailable"
			}
		}
		if !m.LastObserved.IsZero() {
			label += " · " + m.LastObserved.Format(time.TimeOnly)
		}
		p.status.SetText(label)
	case m.ReloadPending:
		p.status.SetText("Reload pending")
	case len(d.rows) == 0 && p.search.Text != "":
		p.status.SetText("No matches")
	default:
		p.status.SetText(strconv.Itoa(len(d.rows)))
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
		d.services.effect.SetText("On save")
		d.apply.SetText("Save & reload")
	} else {
		d.services.effect.SetText("Next start")
		d.apply.SetText("Save for next start")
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
			edits = append(edits, row.Name+" · Default")
		case row.Enabled:
			edits = append(edits, row.Name+" Off → On")
		default:
			edits = append(edits, row.Name+" On → Off")
		}
	}
	text := fmt.Sprintf("%d changes · %s", len(edits), strings.Join(edits, ", "))
	if len(edits) == 1 {
		text = "1 change · " + edits[0]
	}
	if m.Busy != "" {
		d.discard.Disable()
		d.apply.Disable()
	} else {
		d.discard.Enable()
		if m.Selection.HasEnabled() {
			d.apply.Enable()
		} else {
			d.apply.Disable()
			text = "Keep at least one project enabled."
		}
	}
	d.summary.SetText(text)
	d.pending.Show()
}
