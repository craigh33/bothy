//go:build desktop

// Package workspace renders the Bothy desktop dashboard using Fyne.
package workspace

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"

	"github.com/craigh33/bothy/internal/desktop/view/ui"
)

const (
	gap            = 8
	sectionPadding = 12
)

func inset(horizontal, vertical float32, obj fyne.CanvasObject) fyne.CanvasObject {
	return container.New(layout.NewCustomPaddedLayout(vertical, vertical, horizontal, horizontal), obj)
}

func surface(obj fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(ui.Color(ui.ColorNamePanel))
	bg.CornerRadius = 10
	bg.StrokeColor = ui.Color(theme.ColorNameSeparator)
	bg.StrokeWidth = 1
	return container.NewStack(bg, inset(sectionPadding, gap, obj))
}
