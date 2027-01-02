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

// Action keeps Fyne's keyboard, focus, disabled and pointer handling.
type Action struct{ widget.Button }

// Button creates a secondary action with an optional label.
func Button(title string, icon fyne.Resource, f func()) *Action {
	b := &Action{}
	b.Text, b.Icon, b.OnTapped = title, icon, f
	b.Importance = widget.LowImportance
	b.ExtendBaseWidget(b)
	return b
}

func (b *Action) CreateRenderer() fyne.WidgetRenderer {
	return &actionRenderer{WidgetRenderer: b.Button.CreateRenderer(), action: b}
}

type actionRenderer struct {
	fyne.WidgetRenderer

	action *Action
}

func (r *actionRenderer) MinSize() fyne.Size {
	s := r.WidgetRenderer.MinSize()
	if r.action.Text != "" {
		s.Width += 2 * Tight
	}
	return s
}

func (r *actionRenderer) Layout(size fyne.Size) {
	r.WidgetRenderer.Layout(size)
	r.align()
}

func (r *actionRenderer) Refresh() {
	r.WidgetRenderer.Refresh()
	r.align()
}

func (r *actionRenderer) align() {
	if r.action.Text == "" {
		return
	}
	for _, obj := range r.WidgetRenderer.Objects() {
		if caption, ok := obj.(*widget.RichText); ok {
			caption.Move(caption.Position().AddXY(0, -textLift()))
		}
	}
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
