//go:build desktop

package library

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/assets"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
)

const (
	inset  = 14
	radius = 10
	border = 1
)

func card(content fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(ui.Color(theme.ColorNameInputBackground))
	bg.StrokeColor = ui.Color(theme.ColorNameSeparator)
	bg.StrokeWidth = border
	bg.CornerRadius = radius
	return container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(border, border, border, border), content))
}

func (v *View) banner() fyne.CanvasObject {
	v.title = ui.Clipped("")
	v.title.SizeName = theme.SizeNameHeadingText
	v.title.TextStyle.Bold = true
	open := widget.NewButtonWithIcon(i18n.T("Open bothy.yaml"), theme.FolderOpenIcon(), v.actions.Open)
	open.Importance = widget.HighImportance
	create := widget.NewButtonWithIcon(i18n.T("New project"), theme.ContentAddIcon(), v.actions.Create)
	heading := container.New(layout.NewCustomPaddedLayout(0, 0, -theme.InnerPadding(), 0), v.title)
	actions := container.NewVBox(heading, container.NewHBox(open, create))
	art, err := assets.Landscape()
	if err != nil {
		fyne.LogError("Cannot decode Bothy landscape", err)
	}
	scene := canvas.NewImageFromImage(art)
	scene.FillMode = canvas.ImageFillCover
	scene.CornerRadius = radius
	const horizontal = 270
	fade := canvas.NewLinearGradient(ui.Color(theme.ColorNameInputBackground), color.Transparent, horizontal)
	return container.New(
		layout.NewCustomPaddedLayout(0, inset-theme.Padding(), 0, 0),
		card(container.New(bannerLayout{}, actions, scene, fade)),
	)
}

type bannerLayout struct{}

func (bannerLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	const height = 174
	minSize := objects[0].MinSize()
	return fyne.NewSize(minSize.Width+4*inset, max(height, minSize.Height+2*inset))
}

func (bannerLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	actions, scene, fade := objects[0], objects[1], objects[2]
	// Keep the chimney and the sun in frame as the window widens.
	const widest, ratio = 3.25, 3
	width := max(size.Width-size.Height*widest, actions.MinSize().Width+4*inset)
	actions.Resize(fyne.NewSize(width-4*inset, actions.MinSize().Height))
	actions.Move(fyne.NewPos(2*inset, (size.Height-actions.Size().Height)/2))
	if size.Width-width < 2*size.Height {
		scene.Hide()
		fade.Hide()
		return
	}
	scene.Show()
	fade.Show()
	height := min(size.Height, (size.Width-width)/ratio)
	scene.Move(fyne.NewPos(width, (size.Height-height)/2))
	scene.Resize(fyne.NewSize(size.Width-width, height))
	fade.Move(scene.Position())
	const portion = .2
	fade.Resize(fyne.NewSize(scene.Size().Width*portion, height))
}

type searchLayout struct{}

func (searchLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	tabs, search, refresh := objects[0].MinSize(), objects[1].MinSize(), objects[2].MinSize()
	return fyne.NewSize(
		tabs.Width+search.Width+refresh.Width+4*inset,
		max(tabs.Height, search.Height, refresh.Height)+inset,
	)
}

func (searchLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	tabs, search, refresh := objects[0], objects[1], objects[2]
	tabs.Resize(fyne.NewSize(tabs.MinSize().Width, size.Height))
	tabs.Move(fyne.NewPos(inset, 0))
	refresh.Resize(refresh.MinSize())
	right := size.Width - inset - refresh.Size().Width
	refresh.Move(fyne.NewPos(right, (size.Height-refresh.Size().Height)/2))
	const maxSearch = 23
	width := min(theme.TextSize()*maxSearch, right-tabs.Size().Width-3*inset)
	search.Resize(fyne.NewSize(max(search.MinSize().Width, width), search.MinSize().Height))
	search.Move(fyne.NewPos(right-inset-search.Size().Width, (size.Height-search.Size().Height)/2))
}
