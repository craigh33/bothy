//go:build desktop

// Package workspace renders the Bothy desktop dashboard using Fyne.
package workspace

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"

	"github.com/craigh33/bothy/internal/desktop/view/ui"
)

const (
	gap            = 6
	sectionPadding = 14
)

func inset(horizontal, vertical float32, obj fyne.CanvasObject) fyne.CanvasObject {
	return container.New(layout.NewCustomPaddedLayout(vertical, vertical, horizontal, horizontal), obj)
}

func surface(obj fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(ui.Color(ui.ColorNamePanel))
	bg.CornerRadius = 12
	return container.NewStack(bg, inset(sectionPadding, sectionPadding, obj))
}

func space(w, h float32) fyne.CanvasObject {
	r := canvas.NewRectangle(color.Transparent)
	r.SetMinSize(fyne.NewSize(w, h))
	return r
}
