//go:build desktop

package workspace

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/workspace"
)

func (d *dashboard) workspaceContent() fyne.CanvasObject {
	d.name = ui.Clipped("")
	d.name.TextStyle.Bold = true
	d.name.SizeName = theme.SizeNameHeadingText
	d.phase = ui.Clipped("")
	d.phase.Alignment = fyne.TextAlignTrailing
	d.phase.Importance = widget.SuccessImportance
	d.path = ui.Clipped("")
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
	d.launch = ui.Button("Launch options", theme.SettingsIcon(), func() {
		menu := fyne.NewMenu("Launch options",
			fyne.NewMenuItem("Start with options", func() { d.tools.Show(app.Up) }),
			fyne.NewMenuItem("Develop with options", func() { d.tools.Show(app.Dev) }),
		)
		pop := widget.NewPopUpMenu(menu, d.window.Canvas())
		pop.ShowAtRelativePosition(fyne.NewPos(0, d.launch.Size().Height), d.launch)
	})
	refresh := ui.Button("", theme.ViewRefreshIcon(), func() { d.model.Refresh(); d.model.RefreshInventory() })
	auto := widget.NewCheck("Auto refresh", func(enabled bool) {
		d.paused = !enabled
		if d.table != nil {
			d.updateRows()
		}
	})
	auto.SetChecked(true)
	toolbar.Add(d.launch)
	toolbar.Add(layout.NewSpacer())
	toolbar.Add(auto)
	toolbar.Add(refresh)
	top := container.NewVBox(title, d.path, inset(0, theme.InnerPadding(), toolbar))
	split := container.NewVSplit(d.servicesContent(), d.detailContent())
	split.Offset = 0.52
	return container.NewBorder(container.NewVBox(top, d.pendingChanges()), nil, nil, nil, split)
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
}

func (d *dashboard) serviceMenu() {
	m := d.model
	name := m.Selected
	if name == "" {
		return
	}
	menu := fyne.NewMenu(name)
	for _, t := range m.ServiceActions() {
		menu.Items = append(menu.Items, fyne.NewMenuItem(t.Title, func() { d.tools.Show(t.ID) }))
	}
	if len(menu.Items) == 0 {
		d.tools.Show("")
		return
	}
	pop := widget.NewPopUpMenu(menu, d.window.Canvas())
	pop.ShowAtRelativePosition(fyne.NewPos(0, d.details.actions.Size().Height), d.details.actions)
}

func (d *dashboard) copyDetails() {
	fyne.CurrentApp().Clipboard().SetContent(strings.Join(d.details.lines, "\n"))
}
