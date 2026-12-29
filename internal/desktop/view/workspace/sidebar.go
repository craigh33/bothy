//go:build desktop

package workspace

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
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

func (d *dashboard) navigation() fyne.CanvasObject {
	logo := canvas.NewImageFromResource(fyne.NewStaticResource("Icon.png", assets.Icon))
	const logoSize = 40
	logo.SetMinSize(fyne.NewSquareSize(logoSize))
	logo.FillMode = canvas.ImageFillContain
	title := widget.NewLabelWithStyle("Bothy", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameSubHeadingText
	d.workspaceNav = ui.Button(
		i18n.T("Workspace"),
		theme.GridIcon(),
		func() { d.panes.detail = false; d.model.Navigate(viewmodel.WorkspacePage) },
	)
	d.libraryNav = ui.Button(i18n.T("Library"), theme.FolderIcon(), func() { d.model.Navigate(viewmodel.LibraryPage) })
	d.consoleNav = ui.Button(
		i18n.T("Console"),
		theme.ComputerIcon(),
		func() { d.panes.detail = true; d.model.Navigate(viewmodel.ConsolePage) },
	)
	d.active = container.NewHBox(d.workspaceNav, d.libraryNav, d.consoleNav)
	cmds := ui.Button(i18n.T("Commands"), theme.SearchIcon(), func() { d.tools.Show("") })
	prefs := ui.Button("", theme.SettingsIcon(), func() { settings.ShowWithLanguage(d.window, d.rebuild) })
	docs := ui.Button(
		"",
		theme.HelpIcon(),
		func() { d.browse("https://github.com/craigh33/bothy/blob/main/docs/README.md") },
	)
	brand := container.NewHBox(logo, title)
	d.toolbar = container.New(&navLayout{}, brand, d.active, container.NewHBox(cmds, docs, prefs))
	return container.NewVBox(d.toolbar, widget.NewSeparator())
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
	for i, button := range []*widget.Button{d.workspaceNav, d.libraryNav, d.consoleNav} {
		selected := viewmodel.Page(i) == m.Page
		button.Importance = widget.LowImportance
		if selected {
			button.Importance = widget.HighImportance
		}
		button.Refresh()
	}
	if m.Page == viewmodel.LibraryPage {
		d.welcome.Show()
		d.workspace.Hide()
	} else {
		d.welcome.Hide()
		d.workspace.Show()
	}
}

func (d *dashboard) sidebar() fyne.CanvasObject {
	open := ui.Button(i18n.T("Open project"), theme.FolderOpenIcon(), func() { d.tools.Show(app.OpenProject) })
	create := ui.Button(i18n.T("New project"), theme.ContentAddIcon(), func() { d.tools.Show(app.Init) })
	open.Alignment, create.Alignment = widget.ButtonAlignLeading, widget.ButtonAlignLeading
	title := widget.NewLabelWithStyle(i18n.T("Workspaces"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameCaptionText
	head := container.NewVBox(space(sidebarWidth, 0), open, create, widget.NewSeparator(), title)
	d.list = ui.ItemList(func() int { return len(d.projects) }, func() (fyne.CanvasObject, func(int)) {
		name, info := ui.Clipped(""), ui.Clipped("")
		name.TextStyle.Bold = true
		info.SizeName = theme.SizeNameCaptionText
		return container.New(layout.NewCustomPaddedVBoxLayout(0), name, info), func(i int) {
			s := d.projects[i]
			name.Importance = widget.MediumImportance
			if s.Path == d.model.Current.File && s.Environment == d.model.Current.State.Environment {
				name.Importance = widget.SuccessImportance
			}
			name.SetText(s.String())
			name.Refresh()
			info.SetText(s.Cluster)
		}
	})
	d.list.OnSelected = func(i int) {
		d.list.UnselectAll()
		if i >= 0 && i < len(d.projects) {
			d.choose(d.projects[i])
		}
	}
	scene := canvas.NewImageFromResource(fyne.NewStaticResource("landscape.svg", assets.Landscape))
	const landscapeHeight = 90
	scene.SetMinSize(fyne.NewSize(0, landscapeHeight))
	scene.FillMode = canvas.ImageFillCover
	version := ui.Clipped("Bothy   ·   " + d.version)
	version.SizeName = theme.SizeNameCaptionText
	return ui.Rail(
		container.NewBorder(inset(gap, gap, head), container.NewVBox(scene, version), nil, nil, inset(gap, 0, d.list)),
	)
}
