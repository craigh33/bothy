//go:build desktop

package workspace

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/view/ui"
)

type tab struct {
	mark *canvas.Rectangle
}

func (t *tab) build(button *widget.Button) fyne.CanvasObject {
	t.mark = canvas.NewRectangle(color.Transparent)
	t.mark.SetMinSize(fyne.NewSize(1, 2))
	return container.NewBorder(nil, t.mark, nil, nil, button)
}

func (t *tab) selectTab(selected bool) {
	var ink color.Color = color.Transparent
	if selected {
		ink = ui.Color(theme.ColorNamePrimary)
	}
	if t.mark.FillColor != ink {
		t.mark.FillColor = ink
		t.mark.Refresh()
	}
}

func outlined(b fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(ui.Color(ui.ColorNamePanel))
	bg.CornerRadius = theme.Size(theme.SizeNameButtonRadius)
	bg.StrokeColor = ui.Color(theme.ColorNameSeparator)
	bg.StrokeWidth = 1
	return container.NewStack(bg, b)
}
