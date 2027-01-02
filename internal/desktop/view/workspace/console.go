//go:build desktop

package workspace

import (
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

type consolePanel struct {
	search *widget.Entry
	title  *widget.Label
	owner  string
}

func (d *dashboard) consoleContent() fyne.CanvasObject {
	p := &d.consolePanel
	p.title = ui.Clipped(i18n.T("Services"))
	p.title.TextStyle.Bold = true
	p.search = widget.NewEntry()
	p.search.SetPlaceHolder(i18n.T("Search services"))
	p.search.OnChanged = func(string) { d.updateConsole() }
	p.search.Hide()
	find := ui.Button("", ui.Glyph{Symbol: ui.SearchIcon}, nil)
	find.OnTapped = func() {
		if p.search.Visible() {
			p.search.Hide()
			p.search.SetText("")
			find.SetIcon(ui.Glyph{Symbol: ui.SearchIcon})
			return
		}
		p.search.Show()
		find.SetIcon(ui.Glyph{Symbol: "x"})
		d.window.Canvas().Focus(p.search)
	}
	d.console = ui.ItemList(func() int { return len(d.consoleRows) }, func() (fyne.CanvasObject, func(int)) {
		name, state := ui.Clipped(""), ui.Clipped("")
		name.TextStyle.Bold = true
		state.SizeName = ui.SizeNameTable
		state.Alignment = fyne.TextAlignTrailing
		row := container.NewGridWithColumns(2, ui.Line(name), ui.Line(state))
		return ui.Pad(ui.Gap, theme.Padding(), row), func(i int) {
			r := d.consoleRows[i]
			name.SetText(r.Name)
			state.Importance = widget.LowImportance
			if r.State == viewmodel.Ready && !r.Stale && !d.paused {
				state.Importance = widget.SuccessImportance
			}
			state.SetText(i18n.T(string(r.State)))
			state.Refresh()
		}
	})
	d.console.OnSelected = func(i int) {
		if i >= 0 && i < len(d.consoleRows) {
			d.model.Select(d.consoleRows[i].Name, d.model.View)
		}
	}
	head := container.NewBorder(nil, nil, nil, find, ui.Line(p.title))
	return ui.Surface(
		container.NewBorder(container.NewVBox(head, p.search, widget.NewSeparator()), nil, nil, nil, d.console),
	)
}

func (d *dashboard) updateConsole() {
	m, p := d.model, &d.consolePanel
	defer d.workspace.Refresh()
	defer d.body.Refresh()
	if m.Page != viewmodel.ConsolePage {
		return
	}
	if p.owner != m.Current.Owner {
		p.owner = m.Current.Owner
		p.search.SetText("")
	}
	d.consoleRows = viewmodel.Rows(m.Selection, m.Snapshot)
	if query := strings.ToLower(strings.TrimSpace(p.search.Text)); query != "" {
		d.consoleRows = slices.DeleteFunc(
			d.consoleRows,
			func(r viewmodel.Row) bool { return !strings.Contains(strings.ToLower(r.Name), query) },
		)
	}
	p.title.SetText(i18n.T("Services (%d)", len(d.consoleRows)))
	if d.paused || m.Snapshot.Err != nil {
		p.title.SetText(i18n.T("Last known"))
	}
	if len(d.consoleRows) == 0 && p.search.Text != "" {
		p.title.SetText(i18n.T("No matches"))
	}
	d.console.Refresh()
	index := slices.IndexFunc(d.consoleRows, func(r viewmodel.Row) bool { return r.Name == m.Selected })
	if index >= 0 {
		d.console.Select(index)
	} else {
		d.console.UnselectAll()
	}
}
