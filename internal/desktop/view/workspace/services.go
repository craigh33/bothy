//go:build desktop

package workspace

import (
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/workspace"
)

func (d *dashboard) workspaceContent() fyne.CanvasObject {
	d.name = ui.Clipped("")
	d.name.TextStyle.Bold = true
	d.name.SizeName = theme.SizeNameSubHeadingText
	d.phase = ui.Clipped("")
	d.environments = ui.Button("", ui.Glyph{Symbol: "down"}, d.environmentMenu)
	d.environments.IconPlacement = widget.ButtonIconTrailingText
	heading := container.NewBorder(nil, nil, nil, container.NewCenter(outlined(d.environments)), d.name)
	d.launch = ui.Button("", ui.Glyph{Symbol: "more"}, d.workspaceMenu)
	d.lifecycle = widget.NewButton("", nil)
	d.watch = ui.Button("", ui.Glyph{Symbol: "watch"}, nil)
	d.watchFrame, d.lifecycleFrame = outlined(d.watch), outlined(d.lifecycle)
	d.header = container.NewBorder(
		nil,
		nil,
		nil,
		container.NewCenter(
			container.New(
				layout.NewCustomPaddedHBoxLayout(gap),
				d.watchFrame,
				d.lifecycleFrame,
				outlined(d.launch),
			),
		),
		container.New(&headingLayout{name: d.name, extra: d.environments}, heading, d.phase),
	)
	d.readAt = ui.Clipped("")
	d.readAt.SizeName = theme.SizeNameCaptionText
	d.readAt.Importance = widget.LowImportance
	d.refresh = ui.Button("", ui.Glyph{Symbol: "refresh"}, func() { d.model.Refresh(); d.model.RefreshInventory() })
	d.pause = ui.Button("", ui.Glyph{Symbol: "pause"}, func() {
		d.paused = !d.paused
		if !d.paused {
			d.model.Refresh()
		}
		d.render()
	})
	d.warning = ui.Button(i18n.T("Warnings"), ui.Glyph{Symbol: "warning"}, func() { d.showScope(app.Warnings) })
	d.metrics = ui.Button(i18n.T("Metrics"), ui.Glyph{Symbol: "metrics"}, func() { d.showScope(app.Metrics) })
	d.statusBar = container.NewBorder(
		nil,
		nil,
		container.NewHBox(d.pause, d.refresh),
		container.NewHBox(widget.NewLabel(i18n.T("Workspace")), widget.NewSeparator(), d.metrics, d.warning),
		d.readAt,
	)
	foot := container.NewStack(d.statusBar, d.pendingChanges())
	d.panes = &panelLayout{model: d.model}
	compact := widget.NewButtonWithIcon("", theme.NavigateNextIcon(), nil)
	compact.OnTapped = func() { d.panes.detail = !d.panes.detail; d.body.Refresh() }
	d.panes.switcher = compact
	inspector := d.detailContent()
	charts := surface(container.NewVBox(d.details.graphs, d.details.usage))
	d.body = container.New(d.panes, d.servicesContent(), d.consoleContent(), inspector, charts, compact)
	d.panes.table = d.table
	return container.NewBorder(inset(0, gap, d.header), foot, nil, nil, d.body)
}

func (d *dashboard) showScope(view app.View) {
	d.panes.detail = true
	d.model.Select(d.model.Selected, view)
	d.body.Refresh()
}

func (d *dashboard) workspaceMenu() {
	items := []*fyne.MenuItem{}
	w := d.model.Current
	for _, change := range viewmodel.Actions(w.State) {
		secondary := change.Action == workspace.Restart ||
			change.Action == workspace.Stop && w.State.Allows(workspace.Start)
		if secondary && w.State.Allows(change.Action) {
			items = append(items, fyne.NewMenuItem(i18n.T(change.Title), func() { d.review(change, w) }))
		}
	}
	items = append(items, fyne.NewMenuItem(i18n.T("Start with options"), func() { d.tools.Show(app.Up) }),
		fyne.NewMenuItem(i18n.T("Develop with options"), func() { d.tools.Show(app.Dev) }),
		fyne.NewMenuItem(i18n.T("Project file"), func() { ui.Transcript(d.window, w.State.String(), w.File) }))
	if d.version != "" {
		version := fyne.NewMenuItem("Bothy "+d.version, nil)
		version.Disabled = true
		items = append(items, fyne.NewMenuItemSeparator(), version)
	}
	menu := fyne.NewMenu(w.State.String(), items...)
	pop := widget.NewPopUpMenu(menu, d.window.Canvas())
	pop.ShowAtRelativePosition(fyne.NewPos(0, d.launch.Size().Height), d.launch)
}

func (d *dashboard) updateActions() {
	m := d.model
	w := m.Current
	blocked := m.Busy != "" || m.Selection != nil && m.Selection.Changed()
	if !w.State.Allows(workspace.Start) && !w.State.Allows(workspace.Stop) {
		d.lifecycle.Hide()
	}
	if !w.State.Allows(workspace.Watch) && !w.State.Allows(workspace.Unwatch) {
		d.watch.Hide()
	}
	for _, change := range viewmodel.Actions(w.State) {
		if !w.State.Allows(change.Action) || change.Action == workspace.Restart {
			continue
		}
		button := d.lifecycle
		switch change.Action {
		case workspace.Start:
			button.Importance = widget.HighImportance
			button.SetIcon(ui.Glyph{Symbol: "play"})
		case workspace.Stop:
			if w.State.Allows(workspace.Start) {
				continue
			}
			button.Importance = widget.MediumImportance
			button.SetIcon(ui.Glyph{Symbol: "stop", Tone: theme.ColorNameError})
		default:
			button = d.watch
		}
		button.SetText(i18n.T(change.Title))
		button.OnTapped = func() { d.review(change, w) }
		button.Show()
	}
	for _, b := range []*widget.Button{d.lifecycle, d.launch, d.watch, d.environments} {
		if blocked {
			b.Disable()
		} else {
			b.Enable()
		}
	}
	if m.Page == viewmodel.ConsolePage {
		d.watch.Hide()
		d.lifecycle.Hide()
	}
	d.watchFrame.Hidden = !d.watch.Visible()
	d.lifecycleFrame.Hidden = !d.lifecycle.Visible()
	d.header.Refresh()
	d.updateReadTime()
}

func (d *dashboard) updateReadTime() {
	m := d.model
	if m.Snapshot.State.Compose != nil {
		d.metrics.Hide()
		d.warning.Hide()
	} else {
		d.metrics.Show()
		d.warning.Show()
	}
	if d.paused {
		d.pause.SetIcon(ui.Glyph{Symbol: "play"})
		d.readAt.SetText(i18n.T("Refresh paused"))
	} else {
		d.pause.SetIcon(ui.Glyph{Symbol: "pause"})
		d.readAt.SetText("")
		if !m.LastObserved.IsZero() {
			d.readAt.SetText(i18n.T("Updated %s", i18n.Time(m.LastObserved)))
		}
	}
	if m.Snapshot.Err != nil || m.Snapshot.SelectionErr != nil {
		d.readAt.SetText(i18n.T("Unavailable"))
		if !m.LastObserved.IsZero() {
			d.readAt.SetText(i18n.T("Last known · %s", i18n.Time(m.LastObserved)))
		}
	}
}

func (d *dashboard) review(change viewmodel.Change, w workspace.Workspace) {
	target := w.State.String() + "\n" + w.File
	if w.State.Cluster != "" {
		target += "\n" + i18n.T("Cluster") + "   " + w.State.Cluster
	}
	if w.State.Profile != "" {
		target += "\n" + i18n.T("Profile") + "   " + w.State.Profile
	}
	msg := widget.NewLabel(target + "\n\n" + i18n.T(change.Warning))
	msg.Wrapping = fyne.TextWrapBreak
	confirm := dialog.NewCustomWithoutButtons(i18n.T(change.Title), container.NewVScroll(msg), d.window)
	cancel := widget.NewButton(i18n.T("Cancel"), confirm.Hide)
	run := widget.NewButton(i18n.T(change.Title), func() { confirm.Hide(); d.model.Transition(change.Action, w) })
	run.Importance = widget.HighImportance
	if change.Action == workspace.Stop {
		run.Importance = widget.DangerImportance
	}
	confirm.SetButtons([]fyne.CanvasObject{cancel, run})
	const width, height = 500, 265
	size := ui.DialogSize(d.window, width, height)
	if confirm.MinSize().Width > size.Width {
		confirm.SetButtons([]fyne.CanvasObject{container.NewGridWithColumns(1, cancel, run)})
	}
	confirm.Resize(size)
	confirm.Show()
	d.window.Canvas().Focus(cancel)
}

func (d *dashboard) serviceMenu() {
	m := d.model
	if m.Selected == "" {
		return
	}
	menu := fyne.NewMenu(m.Selected)
	preview := m.Snapshot.Preview(m.Selected)
	if sharing.ActionsFor(preview, time.Now()).Open {
		project, file := m.Selected, m.Current.File
		open := func() {
			prompt := strings.Join(sharing.Lines(preview, time.Now(), i18n.T), "\n")
			dialog.ShowConfirm(i18n.T("Open team preview"), prompt, func(ok bool) {
				if !ok {
					return
				}
				if !m.CanOpenPreview(project, file, preview, time.Now()) {
					dialog.ShowInformation(
						i18n.T("Preview unavailable"),
						i18n.T("The link changed or expired. Review the preview again."),
						d.window,
					)
					return
				}
				d.browse(preview.URL)
			}, d.window)
		}
		menu.Items = append(menu.Items, fyne.NewMenuItem(i18n.T("Open team preview"), open))
	}
	if m.Managed() {
		share := fyne.NewMenuItem(i18n.T("Share preview"), d.sharePreview)
		share.Disabled = !m.CanShare()
		menu.Items = append(menu.Items, share)
	}
	for _, t := range m.ServiceActions() {
		menu.Items = append(menu.Items, fyne.NewMenuItem(i18n.T(t.Title), func() { d.tools.Show(t.ID) }))
	}
	if len(menu.Items) == 0 {
		d.tools.Show("")
		return
	}
	pop := widget.NewPopUpMenu(menu, d.window.Canvas())
	pop.ShowAtRelativePosition(fyne.NewPos(0, d.details.actions.Size().Height), d.details.actions)
}

func (d *dashboard) copyDetails() {
	fyne.CurrentApp().Clipboard().SetContent(strings.Join(d.details.raw, "\n"))
}
