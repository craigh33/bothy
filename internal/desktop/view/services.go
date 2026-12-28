//go:build desktop

package view

import (
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/viewmodel"
	"github.com/craigh33/bothy/internal/workspace"
)

func (d *dashboard) workspaceContent() fyne.CanvasObject {
	d.name = clipped("")
	d.name.TextStyle.Bold = true
	d.name.SizeName = theme.SizeNameHeadingText
	d.phase = clipped("")
	d.phase.Alignment = fyne.TextAlignTrailing
	d.phase.Importance = widget.SuccessImportance
	d.path = clipped("")
	d.path.Selectable = true
	d.path.SizeName = theme.SizeNameCaptionText
	title := container.NewGridWithColumns(2, d.name, d.phase)
	toolbar := container.NewHBox()
	icons := []fyne.Resource{
		theme.MediaPlayIcon(),
		theme.MediaStopIcon(),
		theme.MediaReplayIcon(),
		theme.VisibilityIcon(),
	}
	for i, change := range viewmodel.Actions(workspace.State{}) {
		b := widget.NewButtonWithIcon(change.Title, icons[i], nil)
		if change.Action == workspace.Start {
			b.Importance = widget.HighImportance
		}
		d.actions = append(d.actions, b)
		toolbar.Add(b)
	}
	d.launch = button("Launch options", theme.SettingsIcon(), func() {
		menu := fyne.NewMenu("Launch options",
			fyne.NewMenuItem("Start with options", func() { d.tools(app.Up) }),
			fyne.NewMenuItem("Develop with options", func() { d.tools(app.Dev) }),
		)
		pop := widget.NewPopUpMenu(menu, d.window.Canvas())
		pop.ShowAtRelativePosition(fyne.NewPos(0, d.launch.Size().Height), d.launch)
	})
	refresh := button("", theme.ViewRefreshIcon(), func() { d.model.Refresh(); d.loadInventory() })
	auto := widget.NewCheck("Auto refresh", func(enabled bool) { d.paused = !enabled })
	auto.SetChecked(true)
	toolbar.Add(d.launch)
	toolbar.Add(layout.NewSpacer())
	toolbar.Add(auto)
	toolbar.Add(refresh)
	top := container.NewVBox(title, d.path, inset(0, controlPadding, toolbar))
	split := container.NewVSplit(d.servicesContent(), d.detailContent())
	split.Offset = 0.52
	return container.NewBorder(top, nil, nil, nil, split)
}

func (d *dashboard) updateActions() {
	m := d.model
	w := m.Current
	dirty := m.Selection != nil && m.Selection.Changed()
	blocked := m.Busy != "" || dirty
	for i, change := range viewmodel.Actions(w.State) {
		b := d.actions[i]
		b.SetText(change.Title)
		b.OnTapped = func() {
			target := w.State.String() + "\n" + w.File
			if w.State.Cluster != "" {
				target += "\nCluster   " + w.State.Cluster
			}
			msg := widget.NewLabel(target + "\n\n" + change.Warning)
			msg.Wrapping = fyne.TextWrapWord
			confirm := dialog.NewCustomConfirm(
				change.Title+" workspace",
				change.Title,
				"Cancel",
				container.NewVScroll(msg),
				func(ok bool) {
					if ok {
						d.model.Transition(change.Action, w)
					}
				},
				d.window,
			)
			const reviewWidth, reviewHeight = 500, 300
			confirm.Resize(fyne.NewSize(reviewWidth, reviewHeight))
			confirm.Show()
		}
		if blocked || !w.State.Allows(change.Action) {
			b.Disable()
		} else {
			b.Enable()
		}
	}
	if blocked {
		d.launch.Disable()
	} else {
		d.launch.Enable()
	}
	if !dirty || m.Busy != "" {
		d.apply.Disable()
		d.discard.Disable()
	} else {
		d.apply.Enable()
		d.discard.Enable()
	}
}

func (d *dashboard) servicesContent() fyne.CanvasObject {
	d.apply = widget.NewButtonWithIcon("Apply", theme.ConfirmIcon(), d.model.Save)
	d.apply.Importance = widget.HighImportance
	d.discard = button("Discard", theme.CancelIcon(), d.model.Discard)
	d.summary = clipped("")
	d.summary.Alignment = fyne.TextAlignTrailing
	bar := container.NewBorder(
		nil,
		nil,
		heading("Services", sectionTitle, cream),
		container.NewHBox(d.discard, d.apply),
		d.summary,
	)
	labels := container.NewGridWithColumns(5)
	for _, field := range []string{"SERVICE", "LIVE STATE", "SOURCE", "READY", "HOST PORTS"} {
		l := clipped(field)
		l.SizeName = theme.SizeNameCaptionText
		l.Importance = widget.LowImportance
		l.TextStyle.Bold = true
		labels.Add(l)
	}
	header := container.NewBorder(nil, nil, space(iconWidth, 0), space(iconWidth, 0), labels)
	d.table = itemList(func() int { return len(d.rows) }, d.serviceItem)
	d.table.OnSelected = func(i int) {
		if i >= 0 && i < len(d.rows) && d.model.Busy == "" {
			d.model.Select(d.rows[i].Name, d.model.View)
		}
	}
	return surface(container.NewBorder(container.NewVBox(bar, header, widget.NewSeparator()), nil, nil, nil, d.table))
}

func (d *dashboard) serviceItem() (fyne.CanvasObject, func(int)) {
	check := widget.NewCheck("", nil)
	reset := button("", theme.ContentUndoIcon(), nil)
	cells := []*widget.Label{clipped(""), clipped(""), clipped(""), clipped(""), clipped("")}
	cells[0].TextStyle.Bold = true
	fields := container.NewGridWithColumns(len(cells))
	for _, label := range cells {
		fields.Add(label)
	}
	left := container.NewStack(space(iconWidth, 0), check)
	right := container.NewStack(space(iconWidth, 0), reset)
	return container.NewBorder(nil, nil, left, right, fields), func(i int) {
		row := d.rows[i]
		check.OnChanged = nil
		check.SetChecked(row.Enabled)
		check.OnChanged = func(bool) { d.model.Toggle(row.Selection) }
		reset.OnTapped = func() { d.model.Reset(row.Selection) }
		if row.Pinned || d.model.Busy != "" {
			check.Disable()
			reset.Disable()
		} else {
			check.Enable()
			reset.Enable()
		}
		if row.Selection < 0 {
			check.Hide()
			reset.Hide()
		} else {
			check.Show()
			reset.Show()
		}
		name := row.Name
		if row.Edited {
			name += " *"
		}
		switch row.State {
		case "Ready":
			cells[1].Importance = widget.SuccessImportance
		case "Disabled", "Not running":
			cells[1].Importance = widget.LowImportance
		default:
			cells[1].Importance = widget.WarningImportance
		}
		for j, value := range []string{name, row.State, row.Source, row.Ready, row.Ports} {
			cells[j].SetText(value)
		}
	}
}

func (d *dashboard) updateRows() {
	m := d.model
	d.rows = viewmodel.Rows(m.Selection, m.Snapshot)
	var disabled, edits int
	for _, r := range d.rows {
		if r.Selection >= 0 && !r.Enabled {
			disabled++
		}
		if r.Edited {
			edits++
		}
	}
	text := fmt.Sprintf("%d services   ·   %d disabled", len(d.rows), disabled)
	if edits > 0 {
		text = fmt.Sprintf("%d unsaved   ·   Next launch", edits)
		if m.Current.State.Allows(workspace.Unwatch) {
			text = fmt.Sprintf("%d unsaved   ·   Reload on apply", edits)
		}
	} else if m.Current.State.Allows(workspace.Unwatch) {
		text += "   ·   Config watch on"
	}
	d.summary.SetText(text)
	d.table.Refresh()
	index := slices.IndexFunc(d.rows, func(r viewmodel.Row) bool { return r.Name == m.Selected })
	if index >= 0 {
		d.table.Select(index)
	} else {
		d.table.UnselectAll()
	}
}

func (d *dashboard) serviceMenu() {
	m := d.model
	name := m.Selected
	if name == "" {
		return
	}
	menu := fyne.NewMenu(name)
	for _, t := range app.Tools(m.Current, name) {
		if !slices.Contains([]string{app.Shell, app.Connect, app.Follow, app.Restart, app.Source, "repair"}, t.ID) {
			continue
		}
		if t.ID == app.Connect && !slices.Contains([]string{"mysql", "postgis", "postgres"}, name) {
			continue
		}
		menu.Items = append(menu.Items, fyne.NewMenuItem(t.Title, func() { d.tools(t.ID) }))
	}
	if len(menu.Items) == 0 {
		d.tools("")
		return
	}
	pop := widget.NewPopUpMenu(menu, d.window.Canvas())
	pop.ShowAtRelativePosition(fyne.NewPos(0, d.details.actions.Size().Height), d.details.actions)
}

func (d *dashboard) copyDetails() {
	fyne.CurrentApp().Clipboard().SetContent(strings.Join(d.details.lines, "\n"))
}
