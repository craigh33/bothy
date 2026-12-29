//go:build desktop

package workspace

import (
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

func (d *dashboard) consoleContent() fyne.CanvasObject {
	title := widget.NewLabelWithStyle(i18n.T("Services"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	d.console = ui.ItemList(func() int { return len(d.consoleRows) }, func() (fyne.CanvasObject, func(int)) {
		name, state := ui.Clipped(""), ui.Clipped("")
		name.TextStyle.Bold = true
		state.SizeName = theme.SizeNameCaptionText
		return container.New(layout.NewCustomPaddedVBoxLayout(0), name, state), func(i int) {
			row := d.consoleRows[i]
			name.SetText(row.Name)
			state.Importance = widget.LowImportance
			if row.State == viewmodel.Ready && !row.Stale {
				state.Importance = widget.SuccessImportance
			}
			label := i18n.T(string(row.State))
			if row.Stale || d.paused {
				label = i18n.T("Last known · %s", label)
			}
			state.SetText(label)
			state.Refresh()
		}
	})
	d.console.OnSelected = func(i int) {
		if i >= 0 && i < len(d.consoleRows) {
			d.model.Select(d.consoleRows[i].Name, d.model.View)
		}
	}
	return surface(container.NewBorder(title, nil, nil, nil, d.console))
}

func (d *dashboard) updateConsole() {
	m := d.model
	if m.Page == viewmodel.ConsolePage {
		d.consoleRows = viewmodel.Rows(m.Selection, m.Snapshot)
		d.console.Refresh()
		index := slices.IndexFunc(d.consoleRows, func(r viewmodel.Row) bool { return r.Name == m.Selected })
		if index >= 0 {
			d.console.Select(index)
		} else {
			d.console.UnselectAll()
		}
	}
	d.body.Refresh()
	d.workspace.Refresh()
}
