//go:build desktop

package workspace

import (
	"cmp"
	"runtime"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/assets"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/settings"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/desktop/viewmodel/library"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/workspace"
)

func (d *dashboard) resume(p library.Project) {
	w, err := app.Project(d.tools.Client.Home, p.Path, p.Environment)
	if err != nil {
		d.model.Problem = err.Error()
		d.render()
		return
	}
	d.model.Open(w)
}

func (d *dashboard) choose(s workspace.State) {
	if s.Path == d.model.Current.File && s.Environment == d.model.Current.State.Environment {
		d.panes.detail = false
		d.model.Navigate(viewmodel.WorkspacePage)
		return
	}
	if s.Namespace == "" {
		d.resume(library.Project{Path: s.Path, Environment: s.Environment, Name: s.Name})
		return
	}
	d.model.Open(workspace.Workspace{Home: d.tools.Client.Home, File: s.Path, State: s})
}

func (d *dashboard) environmentMenu() {
	m := d.model
	w := m.Current
	menu := fyne.NewMenu(i18n.T("Environment"))
	current := fyne.NewMenuItem(cmp.Or(w.State.Environment, i18n.T("default")), nil)
	current.Checked = true
	current.Disabled = true
	menu.Items = append(menu.Items, current)
	for _, state := range m.Workspaces {
		if state.Path == w.File && state.Environment != w.State.Environment {
			item := fyne.NewMenuItem(cmp.Or(state.Environment, i18n.T("default")), func() { d.choose(state) })
			menu.Items = append(menu.Items, item)
		}
	}
	menu.Items = append(
		menu.Items,
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem(i18n.T("Library"), func() { m.Navigate(viewmodel.LibraryPage) }),
	)
	pop := widget.NewPopUpMenu(menu, d.window.Canvas())
	pop.ShowAtRelativePosition(fyne.NewPos(0, d.environments.Size().Height), d.environments)
}

func (d *dashboard) navigation() fyne.CanvasObject {
	art, err := assets.Logo()
	if err != nil {
		fyne.LogError("Cannot decode Bothy icon", err)
	}
	logo := canvas.NewImageFromImage(art)
	const logoSize = 32
	logo.SetMinSize(fyne.NewSquareSize(logoSize))
	logo.FillMode = canvas.ImageFillContain
	title := widget.NewLabelWithStyle("Bothy", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameSubHeadingText
	d.pageTabs = [3]*ui.Tab{
		ui.NewTab(
			i18n.T("Workspace"),
			"workspace",
			func() { d.panes.detail = false; d.model.Navigate(viewmodel.WorkspacePage) },
		),
		ui.NewTab(i18n.T("Library"), ui.FolderIcon, func() { d.model.Navigate(viewmodel.LibraryPage) }),
		ui.NewTab(
			i18n.T("Console"),
			"console",
			func() { d.panes.detail = true; d.model.Navigate(viewmodel.ConsolePage) },
		),
	}
	d.active = container.NewHBox(d.pageTabs[0], d.pageTabs[1], d.pageTabs[2])
	cmds := ui.Button(i18n.T("Commands"), ui.Glyph{Symbol: ui.SearchIcon}, func() { d.tools.Show("") })
	prefs := ui.Button("", ui.Glyph{Symbol: "settings"}, func() { settings.ShowWithLanguage(d.window, d.rebuild) })
	docs := ui.Button(
		"",
		ui.Glyph{Symbol: "help"},
		func() { d.browse("https://github.com/craigh33/bothy/blob/main/docs/README.md") },
	)
	brand := container.NewHBox(logo, ui.Line(title), ui.Pad(ui.Tight, ui.Gap, widget.NewSeparator()))
	cmds.Alignment = widget.ButtonAlignLeading
	shortcut := widget.NewLabel("Ctrl K")
	if fyne.CurrentDevice().IsMobile() {
		shortcut.Hide()
	} else if runtime.GOOS == "darwin" {
		shortcut.SetText("⌘ K")
	}
	shortcut.SizeName = theme.SizeNameCaptionText
	shortcut.Importance = widget.LowImportance
	const commandWidth = 13
	zone := canvas.NewRectangle(ui.Color(theme.ColorNameBackground))
	zone.CornerRadius = theme.Size(theme.SizeNameButtonRadius)
	// Let the shortcut yield to translated navigation at larger text sizes.
	if theme.TextSize() > theme.DefaultTheme().Size(theme.SizeNameText) {
		shortcut.Hide()
	} else {
		zone.SetMinSize(fyne.NewSize(commandWidth*theme.TextSize(), 1))
	}
	command := outlined(container.NewStack(zone, container.NewBorder(nil, nil, nil, ui.Line(shortcut)), cmds))
	d.toolbar = container.New(&navLayout{}, brand, d.active, container.NewHBox(command, docs, prefs))
	return container.NewStack(
		canvas.NewRectangle(ui.Color(ui.ColorNamePanel)),
		container.NewVBox(ui.Pad(ui.Margin, ui.Gap, d.toolbar), widget.NewSeparator()),
	)
}

func (d *dashboard) updatePage() {
	m := d.model
	if m.Current.File == "" {
		d.active.Hide()
		d.toolbar.Refresh()
		return
	}
	if !d.active.Visible() {
		d.active.Show()
		d.toolbar.Refresh()
	}
	for i := range d.pageTabs {
		d.pageTabs[i].SetSelected(viewmodel.Page(i) == m.Page)
	}
	if m.Page == viewmodel.LibraryPage {
		d.welcome.Show()
		d.workspace.Hide()
		if m.Selection != nil && m.Selection.Changed() {
			d.returnDraft.Show()
		} else {
			d.returnDraft.Hide()
		}
	} else {
		d.welcome.Hide()
		d.returnDraft.Hide()
		d.workspace.Show()
	}
}

func outlined(b fyne.CanvasObject) *fyne.Container {
	bg := canvas.NewRectangle(ui.Color(ui.ColorNamePanel))
	bg.CornerRadius = theme.Size(theme.SizeNameButtonRadius)
	bg.StrokeColor = ui.Color(theme.ColorNameSeparator)
	bg.StrokeWidth = 1
	return container.NewStack(bg, b)
}
