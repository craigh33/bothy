//go:build desktop

// Package view renders the Bothy desktop using Fyne.
package view

import (
	_ "embed"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

//go:embed Icon.png
var icon []byte

//go:embed landscape.svg
var landscape []byte

type bothyTheme struct{ fyne.Theme }

type shade uint32

const (
	ink            shade = 0x0f1a20
	panel          shade = 0x17252c
	soft           shade = 0x9cb6b7
	mint           shade = 0x6fdab9
	cream          shade = 0xeff5f2
	amber          shade = 0xffbb75
	gap                  = 6
	controlPadding       = 7
	sectionPadding       = 14
	sectionTitle         = 18
	iconWidth            = 38
)

func (c shade) RGBA() (uint32, uint32, uint32, uint32) {
	const redShift, greenShift, mask, scale = 16, 8, 255, 257
	return uint32(c>>redShift&mask) * scale, uint32(c>>greenShift&mask) * scale, uint32(c&mask) * scale, mask * scale
}

func (t bothyTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground:
		return ink
	case theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return panel
	case theme.ColorNameForeground:
		return cream
	case theme.ColorNameForegroundOnPrimary, theme.ColorNameInputBackground:
		return ink
	case theme.ColorNamePrimary, theme.ColorNameSuccess, theme.ColorNameHyperlink:
		return mint
	case theme.ColorNameWarning:
		return amber
	case theme.ColorNameError:
		return color.NRGBA{255, 144, 129, 255}
	case theme.ColorNameButton:
		return color.NRGBA{40, 62, 70, 255}
	case theme.ColorNameSeparator:
		return color.NRGBA{46, 64, 70, 255}
	case theme.ColorNameInputBorder:
		return color.NRGBA{75, 100, 104, 255}
	case theme.ColorNameSelection:
		return color.NRGBA{42, 87, 84, 255}
	case theme.ColorNameFocus:
		return color.NRGBA{89, 180, 158, 125}
	case theme.ColorNameDisabledButton:
		return color.NRGBA{31, 47, 54, 255}
	case theme.ColorNamePlaceHolder, theme.ColorNameDisabled:
		return soft
	}
	return t.Theme.Color(name, theme.VariantDark)
}

func (t bothyTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNameButtonRadius, theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return controlPadding
	case theme.SizeNameInnerPadding:
		return controlPadding
	case theme.SizeNamePadding:
		return gap
	}
	return t.Theme.Size(name)
}

func inset(horizontal, vertical float32, obj fyne.CanvasObject) fyne.CanvasObject {
	return container.New(layout.NewCustomPaddedLayout(vertical, vertical, horizontal, horizontal), obj)
}

func heading(text string, size float32, col color.Color) *canvas.Text {
	title := canvas.NewText(text, col)
	title.TextSize = size
	title.TextStyle.Bold = true
	return title
}

func surface(obj fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(panel)
	bg.CornerRadius = 12
	return container.NewStack(bg, inset(sectionPadding, sectionPadding, obj))
}

func clipped(text string) *widget.Label {
	l := widget.NewLabel(text)
	l.Truncation = fyne.TextTruncateEllipsis
	return l
}

func button(title string, icon fyne.Resource, f func()) *widget.Button {
	b := widget.NewButtonWithIcon(title, icon, f)
	b.Importance = widget.LowImportance
	return b
}

func space(w, h float32) fyne.CanvasObject {
	r := canvas.NewRectangle(color.Transparent)
	r.SetMinSize(fyne.NewSize(w, h))
	return r
}

// listItem keeps each recycled row's controls with its update callback.
type listItem struct {
	widget.BaseWidget

	body   fyne.CanvasObject
	update func(int)
}

func (i *listItem) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(i.body) }

func itemList(count func() int, makeRow func() (fyne.CanvasObject, func(int))) *widget.List {
	return widget.NewList(count, func() fyne.CanvasObject {
		obj, update := makeRow()
		item := &listItem{body: obj, update: update}
		item.ExtendBaseWidget(item)
		return item
	}, func(index int, obj fyne.CanvasObject) {
		if row, ok := obj.(*listItem); ok {
			row.update(index)
		}
	})
}
