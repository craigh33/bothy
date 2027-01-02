//go:build desktop

// Package library displays projects without probing their clusters.
package library

import (
	"os"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/desktop/viewmodel/library"
	"github.com/craigh33/bothy/internal/workspace"
)

// View keeps the project search and position when returning to Library.
type View struct {
	*fyne.Container

	history               *library.Library
	actions               Actions
	userHome              string
	title, empty, warning *widget.Label
	search                *widget.Entry
	clear                 *ui.Action
	saved, rows           []workspace.State
	list                  *widget.List
	scope                 library.Scope
	tabs                  []*ui.Tab
}

// Actions are bound by the window that owns the active workspace.
type Actions struct {
	Open, Create, Refresh func()
	Choose                func(workspace.State)
	Current               func() (file, environment string)
}

// New creates first launch and the searchable workspace library.
func New(history *library.Library, actions Actions) *View {
	v := &View{history: history, actions: actions}
	v.userHome, _ = os.UserHomeDir()
	v.empty = ui.Clipped("")
	v.empty.Alignment = fyne.TextAlignCenter
	v.warning = ui.Clipped("")
	v.warning.Importance = widget.WarningImportance
	v.warning.Hide()
	v.list = ui.ItemList(func() int { return len(v.rows) }, v.item)
	v.list.OnSelected = func(i int) {
		v.list.UnselectAll()
		if i >= 0 && i < len(v.rows) {
			actions.Choose(v.rows[i])
		}
	}
	controls := v.controls()
	header := container.New(layout.NewCustomPaddedVBoxLayout(0), controls, v.warning, columns())
	inventory := container.NewBorder(header, nil, nil, nil, container.NewStack(v.list, ui.Line(v.empty)))
	v.clear = ui.Button(i18n.T("Clear recent"), theme.HistoryIcon(), func() {
		history.Clear()
		v.filter()
	})
	location := ui.Clipped(i18n.T("Local inventory") + "   ·   " + v.shortPath(history.Home))
	location.Importance = widget.LowImportance
	location.SizeName = theme.SizeNameCaptionText
	footer := container.NewBorder(nil, nil, widget.NewIcon(theme.FolderIcon()), v.clear, ui.Line(location))
	v.Container = container.NewBorder(v.banner(), footer, nil, nil, card(inventory))
	v.Update(nil, "")
	return v
}

// FocusSearch moves keyboard focus to the library search field.
func (v *View) FocusSearch() {
	if c := fyne.CurrentApp().Driver().CanvasForObject(v.search); c != nil && v.Visible() {
		c.Focus(v.search)
	}
}

func (v *View) controls() fyne.CanvasObject {
	v.search = widget.NewEntry()
	v.search.SetIcon(theme.SearchIcon())
	v.search.SetPlaceHolder(i18n.T("Search workspaces"))
	v.search.OnChanged = func(string) {
		v.filter()
		v.list.ScrollToTop()
	}
	v.search.OnSubmitted = func(string) {
		if len(v.rows) == 1 {
			v.list.Select(0)
		}
	}
	refresh := ui.Button("", theme.ViewRefreshIcon(), v.actions.Refresh)
	tabs := container.NewHBox()
	for scope, title := range []string{"All workspaces", "Recent", "Saved"} {
		tab := ui.NewTab(i18n.T(title), "", func() {
			v.scope = library.Scope(scope)
			v.filter()
			v.list.ScrollToTop()
		})
		tabs.Add(tab)
		v.tabs = append(v.tabs, tab)
	}
	return container.New(&searchLayout{}, tabs, v.search, refresh)
}

// Update refreshes saved phases without resetting the scope, search or scroll.
func (v *View) Update(saved []workspace.State, hint string) {
	v.saved = saved
	v.warning.Hide()
	if hint != "" && hint != "No saved workspaces yet." && hint != "Open a project to begin." {
		v.warning.SetText(i18n.T(hint))
		v.warning.Show()
	}
	v.filter()
}

func (v *View) filter() {
	v.rows = v.history.Filter(v.saved, v.scope, v.search.Text)
	v.list.Refresh()
	recent := v.history.Last().Path != ""
	if recent && v.scope == library.Recent {
		v.clear.Show()
	} else {
		v.clear.Hide()
	}
	v.title.SetText(i18n.T("Library"))
	message := "No matching workspaces"
	switch {
	case !recent && len(v.saved) == 0:
		v.title.SetText(i18n.T("Welcome to Bothy"))
		message = "Open a project to begin."
	case strings.TrimSpace(v.search.Text) != "":
	case v.scope == library.Recent:
		message = "No recent workspaces"
	case v.scope == library.Saved:
		message = "No saved workspaces yet."
	}
	if len(v.rows) == 0 {
		v.list.Hide()
		v.empty.SetText(i18n.T(message))
		v.empty.Show()
	} else {
		v.empty.Hide()
		v.list.Show()
	}
	for i, tab := range v.tabs {
		tab.SetSelected(library.Scope(i) == v.scope)
	}
	total := len(v.rows)
	if v.scope != library.All {
		total = len(v.history.Entries(v.saved, v.search.Text))
	}
	v.tabs[library.All].SetText(i18n.T("All workspaces") + "  " + strconv.Itoa(total))
	v.Refresh()
}

func (v *View) shortPath(path string) string {
	if v.userHome != "" && strings.HasPrefix(path, v.userHome+"/") {
		return "~" + strings.TrimPrefix(path, v.userHome)
	}
	return path
}
