//go:build desktop

package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Tab provides one focusable hit area for navigation, its icon and the active indicator.
type Tab struct {
	widget.Button

	mark    *canvas.Rectangle
	caption *widget.Label
	icon    *widget.Icon
	symbol  string
}

// NewTab creates a tab with an optional leading icon.
func NewTab(title, symbol string, tapped func()) *Tab {
	t := &Tab{caption: widget.NewLabel(title), symbol: symbol, mark: canvas.NewRectangle(color.Transparent)}
	t.Importance = widget.LowImportance
	t.OnTapped = tapped
	t.ExtendBaseWidget(t)
	t.caption.Importance = widget.LowImportance
	t.mark.SetMinSize(fyne.NewSize(1, 2))
	if symbol != "" {
		t.icon = widget.NewIcon(Glyph{Symbol: symbol})
	}
	return t
}

func (t *Tab) AccessibilityLabel() string { return t.caption.Text }

func (t *Tab) CreateRenderer() fyne.WidgetRenderer {
	left, right := float32(Tight), float32(Tight)
	var label fyne.CanvasObject = Line(t.caption)
	if t.icon != nil {
		left = Inset
		label = container.New(layout.NewCustomPaddedHBoxLayout(0), container.NewCenter(t.icon), label)
	}
	text := container.New(layout.NewCustomPaddedLayout(Tight, Tight, left, right), label)
	content := container.NewStack(text, container.NewBorder(nil, t.mark, nil, nil))
	return &ButtonRenderer{WidgetRenderer: t.Button.CreateRenderer(), Label: content}
}

// SetText updates the caption without adding a second button label.
func (t *Tab) SetText(title string) {
	if title != t.caption.Text {
		t.caption.SetText(title)
		t.Refresh()
	}
}

// Selected reports whether this tab is active.
func (t *Tab) Selected() bool { return t.caption.TextStyle.Bold }

// SetSelected updates the active tab without changing keyboard focus.
func (t *Tab) SetSelected(selected bool) {
	if t.caption.TextStyle.Bold == selected {
		return
	}
	t.caption.TextStyle.Bold = selected
	t.caption.Importance = widget.LowImportance
	t.mark.FillColor = color.Transparent
	tone := theme.ColorNamePlaceHolder
	if selected {
		t.caption.Importance = widget.HighImportance
		t.mark.FillColor = Color(theme.ColorNamePrimary)
		tone = theme.ColorNamePrimary
	}
	if t.icon != nil {
		t.icon.SetResource(Glyph{Symbol: t.symbol, Tone: tone})
	}
	t.mark.Refresh()
	t.caption.Refresh()
	t.Refresh()
}

// ButtonRenderer retains native press, hover and focus states beneath a custom Label.
type ButtonRenderer struct {
	fyne.WidgetRenderer

	Label *fyne.Container
}

func (r *ButtonRenderer) MinSize() fyne.Size {
	return r.Label.MinSize().Max(r.WidgetRenderer.MinSize())
}
func (r *ButtonRenderer) Objects() []fyne.CanvasObject {
	return append(r.WidgetRenderer.Objects(), r.Label)
}
func (r *ButtonRenderer) Layout(size fyne.Size) {
	r.WidgetRenderer.Layout(size)
	r.Label.Resize(size)
}
func (r *ButtonRenderer) Refresh() { r.WidgetRenderer.Refresh(); r.Label.Refresh() }
