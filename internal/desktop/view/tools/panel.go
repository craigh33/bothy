//go:build desktop

// Package tools presents the desktop command palette and its forms.
package tools

import (
	"context"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/session"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/tools"
	"github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

// Panel runs tools against the workspace selected when the user opens the palette.
type Panel struct {
	Window   fyne.Window
	Client   app.Client
	Context  context.Context
	Sessions *session.Group
	Model    *workspace.Workspace
}

type commandSearch struct {
	widget.Entry

	move   func(int)
	cancel func()
}

func (s *commandSearch) TypedKey(event *fyne.KeyEvent) {
	switch string(event.Name) {
	case string(fyne.KeyEscape):
		s.cancel()
	case string(fyne.KeyUp):
		s.move(-1)
	case string(fyne.KeyDown):
		s.move(1)
	default:
		s.Entry.TypedKey(event)
	}
}

// Show opens the requested tool or the searchable command palette.
func (p *Panel) Show(id string) {
	m := p.Model
	if m.Busy != "" {
		return
	}
	if m.Selection != nil && m.Selection.Changed() {
		dialog.ShowInformation(i18n.T("Unsaved changes"), i18n.T("Save or discard service changes first."), p.Window)
		return
	}
	w := m.Current
	if w.File == "" {
		w.Home = p.Client.Home
	}
	selected := m.Selected
	if m.Snapshot.ExternalOwner(selected) != "" {
		selected = ""
	}
	catalog := viewmodel.Catalog(w, selected)
	for _, tool := range catalog {
		if tool.ID == id {
			p.form(w, tool)
			return
		}
	}

	p.palette(catalog, func(t app.Tool) { p.form(w, t) })
}

func (p *Panel) palette(catalog []app.Tool, open func(app.Tool)) {
	items, highlight := catalog, 0
	search := &commandSearch{}
	search.ExtendBaseWidget(search)
	search.SetPlaceHolder(i18n.T("Find a command"))
	hint := widget.NewLabel("")
	hint.Wrapping = fyne.TextWrapWord
	hint.SizeName = theme.SizeNameCaptionText
	list := ui.ItemList(func() int { return len(items) }, func() (fyne.CanvasObject, func(int)) {
		marker, title, command := widget.NewLabel("›"), ui.Clipped(""), widget.NewLabel("")
		command.TextStyle.Monospace = true
		command.Alignment = fyne.TextAlignTrailing
		command.SizeName = theme.SizeNameCaptionText
		row := container.NewBorder(nil, nil, ui.Line(marker), ui.Line(command), ui.Line(title))
		return row, func(i int) {
			t := items[i]
			marker.SetText(" ")
			title.TextStyle.Bold = i == highlight
			if i == highlight {
				marker.SetText("›")
			}
			title.SetText(i18n.T(t.Title))
			command.SetText(t.ID)
			row.Refresh()
		}
	})
	canvas := p.Window.Canvas()
	previous := canvas.Focused()
	body := container.NewBorder(search, hint, nil, nil, list)
	show := ui.NewDialog(i18n.T("Commands"), body, p.Window)
	show.OnClosed = func() {
		if previous != nil {
			canvas.Focus(previous)
		}
	}
	search.cancel = show.Hide
	list.OnSelected = func(i int) {
		if i < 0 || i >= len(items) {
			return
		}
		show.Hide()
		open(items[i])
	}
	search.move = func(delta int) {
		if len(items) == 0 {
			return
		}
		highlight = (highlight + delta + len(items)) % len(items)
		list.ScrollTo(highlight)
		hint.SetText(i18n.T(items[highlight].Description))
		body.Refresh()
	}
	search.OnChanged = func(query string) {
		items = viewmodel.Search(catalog, query)
		highlight = 0
		if len(items) == 0 {
			hint.SetText(i18n.T("No matches"))
			body.Refresh()
			return
		}
		search.move(0)
	}
	search.OnSubmitted = func(string) { list.OnSelected(highlight) }
	search.OnChanged("")
	const dialogWidth, dialogHeight = 580, 510
	show.SetActions(
		ui.DialogSize(p.Window, dialogWidth, dialogHeight),
		nil,
		ui.Button(i18n.T("Close"), nil, show.Hide),
	)
	show.Show()
	canvas.Focus(search)
}
