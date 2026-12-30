//go:build desktop

package workspace

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/assets"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	libraryview "github.com/craigh33/bothy/internal/desktop/view/library"
	"github.com/craigh33/bothy/internal/desktop/view/session"
	"github.com/craigh33/bothy/internal/desktop/view/settings"
	"github.com/craigh33/bothy/internal/desktop/view/tools"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/desktop/viewmodel/library"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/workspace"
)

// Options controls startup of the main window.
type Options struct {
	Project *workspace.Workspace
	Version string
	Smoke   bool
}

type dashboard struct {
	sessions                             session.Group
	tools                                tools.Panel
	ctx                                  context.Context
	window                               fyne.Window
	model                                *viewmodel.Workspace
	version                              string
	history                              *library.Library
	library                              *libraryview.View
	opened                               uint64
	workspaceNav, libraryNav, consoleNav *widget.Button
	toolbar, active                      *fyne.Container
	pageTabs                             [3]tab
	returnDraft                          *widget.Button
	consolePanel                         consolePanel
	statusBar                            *fyne.Container
	body                                 *fyne.Container
	panes                                *panelLayout
	console                              *widget.List
	refresh                              *widget.Button
	header                               *fyne.Container
	pause                                *widget.Button
	watch                                *widget.Button
	lifecycle                            *widget.Button
	environments                         *widget.Button
	warning                              *widget.Button
	metrics                              *widget.Button
	readAt                               *widget.Label

	paused, smoke      bool
	welcome, workspace fyne.CanvasObject
	message            *widget.Label
	more               *widget.Button
	footer             *fyne.Container
	name, phase        *widget.Label

	apply, discard, launch *widget.Button
	services               servicePanel
	pending                *fyne.Container
	consoleRows            []viewmodel.Row
	rows                   []viewmodel.Row
	table                  *widget.List
	selected, summary      *widget.Label
	details                detailPanel
}

// Run owns the graphical event loop. Closing the app stops reads and terminal
// sessions. Detached Bothy workers remain available to all clients.
func Run(gui fyne.App, client app.Client, opt Options) error {
	settingsErr := settings.Apply(gui)
	gui.SetIcon(fyne.NewStaticResource("Icon.png", assets.Icon))
	ctx, cancel := context.WithCancel(context.Background())
	w := gui.NewWindow("Bothy")
	w.SetMaster()
	w.SetOnClosed(cancel)
	d := newDashboard(ctx, w, client, opt.Version)
	d.smoke = opt.Smoke
	if settingsErr != nil {
		dialog.ShowInformation(i18n.T("Could not load settings"), settingsErr.Error(), w)
	}
	defer d.model.Close()
	defer d.sessions.Wait()
	defer cancel()
	requestClose := func() {
		if d.model.Selection != nil && d.model.Selection.Changed() {
			dialog.ShowConfirm(
				i18n.T("Discard service edits?"),
				i18n.T("Unsaved changes will be lost."),
				func(ok bool) {
					if ok {
						w.Close()
					}
				},
				w,
			)
			return
		}
		w.Close()
	}
	w.SetCloseIntercept(requestClose)
	if tray, ok := gui.(desktop.App); ok {
		tray.SetSystemTrayIcon(gui.Icon())
		quit := fyne.NewMenuItem(i18n.T("Quit"), requestClose)
		quit.IsQuit = true
		show := fyne.NewMenuItem(i18n.T("Show Bothy"), func() { w.Show(); w.RequestFocus() })
		tray.SetSystemTrayMenu(fyne.NewMenu("Bothy", show, quit))
	}
	d.model.RefreshInventory()
	if opt.Project != nil {
		d.model.Open(*opt.Project)
	} else if recent := d.history.Last(); !opt.Smoke && recent.Path != "" {
		d.resume(recent)
	}
	go d.poll()
	if opt.Smoke {
		time.AfterFunc(time.Second, func() { fyne.Do(w.Close) })
	}
	w.ShowAndRun()
	if opt.Smoke && opt.Project != nil && (d.model.Selection == nil || d.model.Problem != "") {
		return fmt.Errorf("could not open the smoke-test project: %s", cmp.Or(d.model.Problem, "no services loaded"))
	}
	return nil
}

func newDashboard(ctx context.Context, w fyne.Window, client app.Client, version string) *dashboard {
	d := &dashboard{ctx: ctx, window: w, version: version}
	d.model = viewmodel.NewWorkspace(client, fyne.Do, d.render)
	d.tools = tools.Panel{Window: w, Client: client, Context: ctx, Sessions: &d.sessions, Model: d.model}
	d.history = library.New(client.Home, fyne.CurrentApp().Preferences())
	d.rebuild()
	const windowWidth, windowHeight = 1280, 800
	w.Resize(fyne.NewSize(windowWidth, windowHeight))
	for _, binding := range []struct {
		key fyne.KeyName
		id  string
	}{{fyne.KeyK, ""}, {fyne.KeyO, app.OpenProject}, {fyne.KeyN, app.Init}} {
		shortcut := &desktop.CustomShortcut{KeyName: binding.key, Modifier: fyne.KeyModifierShortcutDefault}
		w.Canvas().AddShortcut(shortcut, func(fyne.Shortcut) {
			if w.Canvas().Overlays().Top() == nil {
				d.tools.Show(binding.id)
			}
		})
	}
	find := &desktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierShortcutDefault}
	w.Canvas().AddShortcut(find, func(fyne.Shortcut) { d.focusSearch() })
	w.Canvas().SetOnTypedRune(func(key rune) {
		if key == '/' {
			d.focusSearch()
		}
	})
	return d
}

func (d *dashboard) focusSearch() {
	c := d.window.Canvas()
	if _, typing := c.Focused().(*widget.Entry); typing || c.Overlays().Top() != nil {
		return
	}
	switch {
	case d.welcome.Visible():
		d.library.FocusSearch()
	case d.model.Page == viewmodel.ConsolePage && d.details.search.Visible():
		d.panes.detail = true
		d.body.Refresh()
		c.Focus(d.details.filter)
	case d.model.Page == viewmodel.ConsolePage:
		d.panes.detail = false
		d.panes.expanded = false
		d.consolePanel.search.Show()
		d.body.Refresh()
		c.Focus(d.consolePanel.search)
	default:
		d.panes.detail = false
		d.body.Refresh()
		if !d.services.search.Visible() {
			d.services.find.OnTapped()
		}
		c.Focus(d.services.search)
	}
}

func (d *dashboard) poll() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	count := 0
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			count++
			inventory := count%5 == 0
			fyne.Do(func() {
				if d.ctx.Err() != nil {
					return
				}
				if inventory {
					d.model.RefreshInventory()
				}
				if !d.paused && d.model.Page != viewmodel.LibraryPage {
					d.model.Refresh()
				}
			})
		}
	}
}

const navMargin = 20

func (d *dashboard) browse(address string) {
	u, err := url.Parse(address)
	if err == nil && u.Scheme != "https" && u.Scheme != "http" {
		err = errors.New("expected a web address")
	}
	if err == nil {
		err = fyne.CurrentApp().OpenURL(u)
	}
	if err != nil {
		dialog.ShowError(err, d.window)
	}
}

func (d *dashboard) render() {
	m := d.model
	w := m.Current
	if m.Opened != d.opened {
		d.opened = m.Opened
		if !d.smoke {
			d.history.Remember(w)
		}
		d.paused = false
		d.panes.detail = false
	}
	d.library.Update(m.Workspaces, m.InventoryHint)
	d.message.Importance = widget.MediumImportance
	d.more.Hide()
	if m.Busy == "" && m.Problem != "" {
		d.message.Importance = widget.DangerImportance
		d.more.Show()
	}
	d.message.SetText(cmp.Or(i18n.T(m.Busy), m.Problem, i18n.T(m.Notice)))
	d.message.Refresh()
	if d.message.Text == "" {
		d.footer.Hide()
	} else {
		d.footer.Show()
	}
	d.updatePage()
	if w.File == "" || m.Page == viewmodel.LibraryPage {
		return
	}
	d.name.SetText(w.State.String())

	phase := i18n.T(cmp.Or(w.State.Phase, "Not started"))
	switch w.State.Phase {
	case "failed", "watch ended":
		d.phase.Importance = widget.DangerImportance
	case "running":
		phase = i18n.T("Running")
		d.phase.Importance = widget.SuccessImportance
	case "watching":
		phase = i18n.T("Watching")
		d.phase.Importance = widget.SuccessImportance
	default:
		d.phase.Importance = widget.MediumImportance
	}

	cluster := cmp.Or(w.State.Cluster, i18n.T("Auto runtime"))
	profile := cmp.Or(w.State.Profile, i18n.T("Default profile"))
	if w.State.Runtime != "" {
		cluster = library.Runtime(w.State.Runtime) + "   ·   " + cluster
	}
	d.phase.SetText(phase + "   ·   " + cluster + "   ·   " + profile)
	d.phase.Refresh()
	d.updateActions()
	d.updateRows()
	d.updateDetails()
	d.updateConsole()
}

// Rebuild only the widgets on a language change. Keep the workspace, draft
// edits and terminal sessions attached to the same model.
func (d *dashboard) rebuild() {
	w := d.window
	wasDetail := d.panes != nil && d.panes.detail
	old := d.details
	d.details = detailPanel{}
	d.services = servicePanel{}
	d.message = ui.Clipped("")

	d.library = libraryview.New(d.history, libraryview.Actions{
		Open: func() { d.tools.Show(app.OpenProject) }, Create: func() { d.tools.Show(app.Init) },
		Refresh: d.model.RefreshInventory, Choose: d.choose,
		Current: func() (string, string) { return d.model.Current.File, d.model.Current.State.Environment },
	})
	d.returnDraft = ui.Button(
		i18n.T("Review unsaved changes"),
		theme.NavigateBackIcon(),
		func() { d.model.Navigate(viewmodel.WorkspacePage) },
	)
	d.returnDraft.Hide()
	d.welcome = container.NewBorder(d.returnDraft, nil, nil, nil, d.library.Container)
	d.workspace = d.workspaceContent()
	d.workspace.Hide()
	d.more = ui.Button(
		i18n.T("Details"),
		theme.InfoIcon(),
		func() { ui.Transcript(d.window, i18n.T("Workspace"), d.message.Text) },
	)
	d.more.Hide()
	d.footer = container.NewBorder(nil, nil, nil, d.more, d.message)
	pages := container.NewStack(d.welcome, d.workspace)
	main := container.NewBorder(d.navigation(), d.footer, nil, nil, inset(navMargin, gap, pages))
	w.SetPadded(false)
	w.SetContent(main)

	d.panes.detail = wasDetail
	if old.filter != nil {
		d.details.owner = old.owner
		d.details.saved = old.saved
		d.details.current = old.current
		d.details.wrap.SetChecked(old.wrap.Checked)
		d.details.filter.SetText(old.filter.Text)
	}
	d.render()
	w.Content().Refresh()
	if old.list != nil {
		d.details.list.ScrollToOffset(old.list.GetScrollOffset())
	}
}
