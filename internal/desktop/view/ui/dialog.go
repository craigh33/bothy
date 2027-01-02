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

// Dialog keeps the title and actions visible while its content scrolls.
type Dialog struct {
	*widget.PopUp

	actions  *fyne.Container
	OnClosed func()
}

// NewDialog uses one set of margins for reviews, commands and forms.
func NewDialog(title string, body fyne.CanvasObject, parent fyne.Window) *Dialog {
	heading := Clipped(title)
	heading.SizeName = theme.SizeNameSubHeadingText
	heading.TextStyle.Bold = true
	actions := container.NewStack()
	header := container.NewVBox(heading, widget.NewSeparator())
	form := container.NewBorder(header, actions, nil, nil, Pad(0, Gap, body))
	return &Dialog{PopUp: widget.NewModalPopUp(Pad(Gap, Gap, form), parent.Canvas()), actions: actions}
}

// SetActions aligns the primary action on the right, with room for translated labels.
func (d *Dialog) SetActions(size fyne.Size, secondary, primary fyne.CanvasObject) {
	const actionWidth = 96
	slot := canvas.NewRectangle(color.Transparent)
	slot.SetMinSize(fyne.NewSize(actionWidth, 0))
	var row fyne.CanvasObject = container.NewStack(slot, primary)
	if secondary != nil {
		row = container.New(layout.NewCustomPaddedHBoxLayout(Gap), secondary, row)
	}
	d.actions.Objects = []fyne.CanvasObject{container.NewHBox(layout.NewSpacer(), row)}
	d.actions.Refresh()
	if secondary != nil && d.MinSize().Width > size.Width {
		d.actions.Objects = []fyne.CanvasObject{container.NewGridWithColumns(1, secondary, primary)}
		d.actions.Refresh()
	}
	d.Resize(size)
}

// Hide releases the modal focus before notifying the caller.
func (d *Dialog) Hide() {
	d.PopUp.Hide()
	if d.OnClosed != nil {
		d.OnClosed()
	}
}
