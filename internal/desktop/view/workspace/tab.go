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
	widget.Button

	mark    *canvas.Rectangle
	caption *widget.Label
	icon    *widget.Icon
	symbol  string
}

func newTab(title, symbol string, tapped func()) *tab {
	t := &tab{caption: widget.NewLabel(title), symbol: symbol, mark: canvas.NewRectangle(color.Transparent)}
	t.Importance = widget.LowImportance
	t.OnTapped = tapped
	t.ExtendBaseWidget(t)
	t.caption.Importance = widget.LowImportance
	t.mark.SetMinSize(fyne.NewSize(1, 2))
	if symbol != "" {
		t.icon = widget.NewIcon(ui.Glyph{Symbol: symbol})
	}
	return t
}

func (t *tab) AccessibilityLabel() string { return t.caption.Text }

func (t *tab) CreateRenderer() fyne.WidgetRenderer {
	var icon fyne.CanvasObject
	if t.icon != nil {
		icon = container.NewCenter(t.icon)
	}
	content := container.NewBorder(nil, t.mark, icon, nil, t.caption)
	return &buttonRenderer{WidgetRenderer: t.Button.CreateRenderer(), label: content}
}

func (t *tab) selectTab(selected bool) {
	if t.caption.TextStyle.Bold == selected {
		return
	}
	t.caption.TextStyle.Bold = selected
	t.caption.Importance = widget.LowImportance
	t.mark.FillColor = color.Transparent
	tone := theme.ColorNamePlaceHolder
	if selected {
		t.caption.Importance = widget.HighImportance
		t.mark.FillColor = ui.Color(theme.ColorNamePrimary)
		tone = theme.ColorNamePrimary
	}
	if t.icon != nil {
		t.icon.SetResource(ui.Glyph{Symbol: t.symbol, Tone: tone})
	}
	t.Refresh()
}

func outlined(b fyne.CanvasObject) *fyne.Container {
	bg := canvas.NewRectangle(ui.Color(ui.ColorNamePanel))
	bg.CornerRadius = theme.Size(theme.SizeNameButtonRadius)
	bg.StrokeColor = ui.Color(theme.ColorNameSeparator)
	bg.StrokeWidth = 1
	return container.NewStack(bg, b)
}
