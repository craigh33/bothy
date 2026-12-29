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
	"github.com/craigh33/bothy/internal/desktop/view/settings"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
)

func (d *dashboard) sidebar() fyne.CanvasObject {
	logo := canvas.NewImageFromResource(fyne.NewStaticResource("Icon.png", assets.Icon))
	const logoSize = 48
	logo.SetMinSize(fyne.NewSquareSize(logoSize))
	logo.FillMode = canvas.ImageFillContain
	title := widget.NewLabelWithStyle("Bothy", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameHeadingText
	brand := container.NewHBox(logo, container.NewCenter(title))
	workspaces := widget.NewLabelWithStyle("WORKSPACES", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	workspaces.SizeName = theme.SizeNameCaptionText
	tools := widget.NewButtonWithIcon("All tools", theme.SearchIcon(), func() { d.tools.Show("") })
	open := ui.Button("Open project", theme.FolderOpenIcon(), func() { d.tools.Show(app.OpenProject) })
	create := ui.Button("New project", theme.ContentAddIcon(), func() { d.tools.Show(app.Init) })
	open.Alignment = widget.ButtonAlignLeading
	create.Alignment = widget.ButtonAlignLeading
	head := container.NewVBox(
		space(sidebarWidth, 2),
		brand,
		space(0, gap),
		tools,
		open,
		create,
		widget.NewSeparator(),
		container.NewBorder(
			nil,
			nil,
			nil,
			ui.Button("", theme.ViewRefreshIcon(), d.model.RefreshInventory),
			workspaces,
		),
	)
	d.listHint = ui.Clipped(d.model.InventoryHint)
	d.listHint.Wrapping = fyne.TextWrapWord
	d.listHint.Truncation = fyne.TextTruncateOff
	d.list = ui.ItemList(func() int { return len(d.model.Workspaces) }, func() (fyne.CanvasObject, func(int)) {
		name, info := ui.Clipped(""), ui.Clipped("")
		name.TextStyle.Bold = true
		info.SizeName = theme.SizeNameCaptionText
		return container.New(layout.NewCustomPaddedVBoxLayout(-10), name, info), func(i int) {
			s := d.model.Workspaces[i]
			name.Importance = widget.MediumImportance
			if s.Namespace == d.model.Current.Namespace {
				name.Importance = widget.SuccessImportance
			}
			name.SetText(s.String())
			name.Refresh()
			info.SetText(s.Phase + "  ·  " + s.Namespace)
		}
	})
	d.list.OnSelected = func(i int) {
		d.list.UnselectAll()
		d.model.OpenSaved(i)
	}
	docs := ui.Button(
		"Documentation",
		theme.HelpIcon(),
		func() { d.browse("https://github.com/craigh33/bothy/blob/main/docs/README.md") },
	)
	docs.Alignment = widget.ButtonAlignLeading
	settingsButton := ui.Button("Settings", theme.SettingsIcon(), func() { settings.Show(d.window) })
	settingsButton.Alignment = widget.ButtonAlignLeading
	bottom := container.NewVBox(widget.NewSeparator(), docs, settingsButton, ui.Clipped("Bothy   ·   "+d.version))
	nav := container.NewBorder(head, bottom, nil, nil, container.NewBorder(d.listHint, nil, nil, nil, d.list))
	return ui.Rail(inset(navMargin, navMargin, nav))
}

func (d *dashboard) welcomeContent() fyne.CanvasObject {
	banner := canvas.NewImageFromResource(fyne.NewStaticResource("landscape.svg", assets.Landscape))
	banner.FillMode = canvas.ImageFillCover
	const bannerWidth, bannerHeight = 440, 204
	banner.SetMinSize(fyne.NewSize(bannerWidth, bannerHeight))
	intro := widget.NewLabelWithStyle("Your development workspaces", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	intro.SizeName = theme.SizeNameHeadingText
	intro.Wrapping = fyne.TextWrapWord
	lead := widget.NewLabel("Open a bothy.yaml file or create one from a Dockerfile, image or Compose project.")
	lead.Wrapping = fyne.TextWrapWord
	open := widget.NewButtonWithIcon("Open project", theme.FolderOpenIcon(), func() { d.tools.Show(app.OpenProject) })
	open.Importance = widget.HighImportance
	create := widget.NewButtonWithIcon("New project", theme.ContentAddIcon(), func() { d.tools.Show(app.Init) })
	quick := container.NewGridWithColumns(
		2,
		d.card("Runtimes", "Compare Kubernetes targets and image support.", "providers", theme.ComputerIcon()),
		d.card("Add-ons", "Explore databases, queues and cloud emulators.", "addons", theme.StorageIcon()),
	)
	return container.NewVScroll(
		container.NewVBox(
			space(0, gap),
			banner,
			space(0, sectionPadding),
			inset(gap, 0, intro),
			lead,
			inset(gap, 0, container.NewHBox(open, create)),
			space(0, sectionPadding),
			quick,
		),
	)
}

func (d *dashboard) card(title, help, id string, res fyne.Resource) fyne.CanvasObject {
	hint := widget.NewLabel(help)
	hint.Wrapping = fyne.TextWrapWord
	return surface(
		container.NewVBox(
			container.NewBorder(
				nil,
				nil,
				widget.NewIcon(res),
				ui.Button("", theme.NavigateNextIcon(), func() { d.tools.Show(id) }),
				widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			),
			hint,
		),
	)
}
