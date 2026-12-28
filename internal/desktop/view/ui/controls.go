//go:build desktop

// Package ui provides widgets shared across desktop views.
package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// Clipped presents a single line with an ellipsis when space is limited.
func Clipped(text string) *widget.Label {
	l := widget.NewLabel(text)
	l.Truncation = fyne.TextTruncateEllipsis
	return l
}

// Button creates a secondary action with an optional label.
func Button(title string, icon fyne.Resource, f func()) *widget.Button {
	b := widget.NewButtonWithIcon(title, icon, f)
	b.Importance = widget.LowImportance
	return b
}

// listItem keeps each recycled row's controls with its update callback.
type listItem struct {
	widget.BaseWidget

	body   fyne.CanvasObject
	update func(int)
}

func (i *listItem) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(i.body) }

// ItemList binds each recycled row to its own controls.
func ItemList(count func() int, makeRow func() (fyne.CanvasObject, func(int))) *widget.List {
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
