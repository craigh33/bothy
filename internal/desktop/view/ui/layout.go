//go:build desktop

package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Layout distances are logical pixels. Text, icons and row heights scale independently.
const (
	Tight   = 4
	Gap     = 8
	Inset   = 12
	Section = 16
	Margin  = 20
	Radius  = 8
)

// Pad adds a symmetric inset around a component.
func Pad(horizontal, vertical float32, obj fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedLayout(vertical, vertical, horizontal, horizontal), obj)
}

// Panel draws a single shared border around a group of related controls.
func Panel(obj fyne.CanvasObject) *fyne.Container {
	bg := canvas.NewRectangle(Color(ColorNamePanel))
	bg.CornerRadius = Radius
	bg.StrokeColor = Color(theme.ColorNameSeparator)
	bg.StrokeWidth = 1
	return container.NewStack(bg, obj)
}

// Surface insets the content of a workspace panel.
func Surface(obj fyne.CanvasObject) *fyne.Container {
	return Panel(Pad(Inset, Gap, obj))
}

// Fyne centres a font's line box. The visible body of the proportional UI
// font sits about a tenth of an em below its centre, including descenders.
func textLift() float32 {
	const opticalOffset = 0.1
	return theme.TextSize() * opticalOffset
}

// Line gives a label its natural height and the full available width for ellipsis.
func Line(label *widget.Label) *fyne.Container {
	return container.New(lineLayout{}, label)
}

type lineLayout struct{}

func (lineLayout) MinSize(o []fyne.CanvasObject) fyne.Size { return o[0].MinSize() }

func (lineLayout) Layout(o []fyne.CanvasObject, size fyne.Size) {
	child := o[0]
	h := child.MinSize().Height
	y := (size.Height - h) / 2
	if l, ok := child.(*widget.Label); ok && !l.TextStyle.Monospace {
		y -= textLift()
	}
	child.Resize(fyne.NewSize(size.Width, h))
	child.Move(fyne.NewPos(0, y))
}

// SelectField gives choices the same visible boundary as adjacent text inputs.
func SelectField(pick *widget.Select) *fyne.Container {
	edge := canvas.NewRectangle(Color(theme.ColorNameInputBorder))
	edge.CornerRadius = theme.InputRadiusSize() + 1
	return container.NewStack(edge, Pad(1, 1, pick))
}
