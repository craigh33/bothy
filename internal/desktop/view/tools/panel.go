//go:build desktop

// Package tools presents the desktop command palette and its forms.
package tools

import (
	"context"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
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

// Show opens the requested tool or the searchable command palette.
func (p *Panel) Show(id string) {
	m := p.Model
	if m.Busy != "" {
		return
	}
	if m.Selection != nil && m.Selection.Changed() {
		dialog.ShowInformation("Unsaved changes", "Apply or discard service changes first.", p.Window)
		return
	}
	w := m.Current
	if w.File == "" {
		w.Home = p.Client.Home
	}
	catalog := viewmodel.Catalog(w, m.Selected)
	for _, tool := range catalog {
		if tool.ID == id {
			p.form(w, tool)
			return
		}
	}
	items := catalog
	search := widget.NewEntry()
	search.SetPlaceHolder("Find a tool by name or command…")
	hint := ui.Clipped("")
	list := ui.ItemList(func() int { return len(items) }, func() (fyne.CanvasObject, func(int)) {
		title, description := ui.Clipped(""), ui.Clipped("")
		title.TextStyle.Bold = true
		description.SizeName = theme.SizeNameCaptionText
		return container.New(layout.NewCustomPaddedVBoxLayout(-8), title, description), func(i int) {
			t := items[i]
			title.SetText(t.Title + "    ·    " + t.ID)
			description.SetText(t.Group + "    " + t.Description)
		}
	})
	show := dialog.NewCustom("All tools", "Close", container.NewBorder(search, hint, nil, nil, list), p.Window)
	list.OnSelected = func(i int) {
		if i < 0 || i >= len(items) {
			return
		}
		show.Hide()
		p.form(w, items[i])
	}
	search.OnChanged = func(query string) {
		items = app.SearchTools(catalog, query)
		list.Refresh()
		list.ScrollToTop()
		hint.SetText(fmt.Sprintf("%d tools    ·    Enter opens the first match", len(items)))
	}
	search.OnSubmitted = func(string) {
		if len(items) > 0 {
			list.Select(0)
		}
	}
	search.OnChanged("")
	const dialogWidth, dialogHeight = 580, 510
	show.Resize(fyne.NewSize(dialogWidth, dialogHeight))
	show.Show()
	p.Window.Canvas().Focus(search)
}
