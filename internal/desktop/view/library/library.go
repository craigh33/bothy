//go:build desktop

// Package library displays projects without probing their clusters.
package library

import (
	"cmp"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/assets"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/desktop/viewmodel/library"
	"github.com/craigh33/bothy/internal/workspace"
)

// View keeps the project search and position when returning to Library.
type View struct {
	*fyne.Container

	history      *library.Library
	title, empty *widget.Label
	search       *widget.Entry
	clear        *widget.Button
	saved, rows  []workspace.State
	list         *widget.List
}

// Actions are bound by the window that owns the active workspace.
type Actions struct {
	Open, Create, Refresh func()
	Choose                func(workspace.State)
}

// New creates first launch and the searchable workspace library.
func New(history *library.Library, actions Actions) *View {
	v := &View{history: history}
	banner := canvas.NewImageFromResource(fyne.NewStaticResource("landscape.svg", assets.Landscape))
	banner.FillMode = canvas.ImageFillCover
	const bannerHeight = 214
	banner.SetMinSize(fyne.NewSize(0, bannerHeight))
	v.title = ui.Clipped("")
	v.title.SizeName = theme.SizeNameHeadingText
	v.title.TextStyle.Bold = true
	open := widget.NewButtonWithIcon(i18n.T("Open bothy.yaml"), theme.FolderOpenIcon(), actions.Open)
	open.Importance = widget.HighImportance
	create := widget.NewButtonWithIcon(i18n.T("New project"), theme.ContentAddIcon(), actions.Create)
	v.search = widget.NewEntry()
	v.search.SetPlaceHolder(i18n.T("Search workspaces"))
	v.search.OnChanged = func(string) { v.filter(); v.list.ScrollToTop() }
	v.empty = ui.Clipped("")
	v.empty.Alignment = fyne.TextAlignCenter
	v.list = ui.ItemList(func() int { return len(v.rows) }, v.item)
	v.list.OnSelected = func(i int) {
		v.list.UnselectAll()
		if i >= 0 && i < len(v.rows) {
			actions.Choose(v.rows[i])
		}
	}
	v.clear = ui.Button(
		i18n.T("Clear recent"),
		theme.ContentClearIcon(),
		func() { history.Clear(); v.Update(v.saved, "") },
	)
	refresh := ui.Button("", theme.ViewRefreshIcon(), actions.Refresh)
	header := container.NewVBox(
		banner,
		container.NewBorder(nil, nil, nil, container.NewHBox(create, open), v.title),
		container.NewBorder(nil, nil, nil, container.NewHBox(v.clear, refresh), v.search),
	)
	v.Container = container.NewBorder(header, nil, nil, nil, container.NewStack(v.list, container.NewCenter(v.empty)))
	return v
}

// Update refreshes the saved phase without changing the current project.
func (v *View) Update(saved []workspace.State, hint string) {
	v.saved = saved
	v.title.SetText(i18n.T("Library"))
	if v.history.Last().Path == "" {
		v.clear.Hide()
	} else {
		v.clear.Show()
	}
	if len(saved) == 0 && v.history.Last().Path == "" {
		v.title.SetText(i18n.T("Welcome to Bothy"))
		v.search.Hide()
		v.search.SetText("")
	} else {
		v.search.Show()
	}
	v.filter()
	if hint != "" && hint != "No saved workspaces yet." && hint != "Open a project to begin." {
		v.empty.SetText(i18n.T(hint))
		if len(v.rows) == 0 {
			v.empty.Show()
		}
	}
	v.Refresh()
}

func (v *View) filter() {
	v.rows = v.history.Entries(v.saved, v.search.Text)
	v.list.Refresh()
	if len(v.rows) == 0 && v.search.Text != "" {
		v.empty.SetText(i18n.T("No matching workspaces"))
		v.empty.Show()
	} else {
		v.empty.Hide()
	}
}

func (v *View) item() (fyne.CanvasObject, func(int)) {
	title, path := ui.Clipped(""), ui.Clipped("")
	title.TextStyle.Bold = true
	path.SizeName = theme.SizeNameCaptionText
	path.Importance = widget.LowImportance
	target, phase := ui.Clipped(""), ui.Clipped("")
	info := container.New(layout.NewCustomPaddedVBoxLayout(0), title, path)
	details := container.NewGridWithColumns(2, target, phase)
	row := container.NewBorder(
		nil,
		nil,
		widget.NewIcon(theme.FolderIcon()),
		widget.NewIcon(theme.NavigateNextIcon()),
		container.NewGridWithColumns(2, info, details),
	)
	return row, func(i int) {
		s := v.rows[i]
		title.SetText(s.String())
		path.SetText(s.Path)
		target.SetText(cmp.Or(s.Cluster, "—"))
		phase.SetText(i18n.T(cmp.Or(s.Phase, "Not started")))
	}
}
