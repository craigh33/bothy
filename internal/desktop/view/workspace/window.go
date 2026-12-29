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
	"github.com/craigh33/bothy/internal/desktop/view/session"
	"github.com/craigh33/bothy/internal/desktop/view/settings"
	"github.com/craigh33/bothy/internal/desktop/view/tools"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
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
	sessions               session.Group
	tools                  tools.Panel
	ctx                    context.Context
	window                 fyne.Window
	model                  *viewmodel.Workspace
	version                string
	list                   *widget.List
	listHint               *widget.Label
	paused                 bool
	welcome, workspace     fyne.CanvasObject
	message                *widget.Label
	more                   *widget.Button
	name, phase, path      *widget.Label
	actions                []*widget.Button
	apply, discard, launch *widget.Button
	rows                   []viewmodel.Row
	table                  *widget.List
	pending                *fyne.Container
	services               servicePanel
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
	if settingsErr != nil {
		dialog.ShowInformation(i18n.T("Could not load settings"), settingsErr.Error(), w)
	}
	defer d.model.Close()
	defer d.sessions.Wait()
	defer cancel()
	requestClose := func() {
		if d.model.Selection != nil && d.model.Selection.Changed() {
			dialog.ShowConfirm("Discard service edits?", "Unsaved changes will be lost.", func(ok bool) {
				if ok {
					w.Close()
				}
			}, w)
			return
		}
		w.Close()
	}
	w.SetCloseIntercept(requestClose)
	if tray, ok := gui.(desktop.App); ok {
		tray.SetSystemTrayIcon(gui.Icon())
		quit := fyne.NewMenuItem("Quit", requestClose)
		quit.IsQuit = true
		show := fyne.NewMenuItem("Show Bothy", func() { w.Show(); w.RequestFocus() })
		tray.SetSystemTrayMenu(fyne.NewMenu("Bothy", show, quit))
	}
	d.model.RefreshInventory()
	if opt.Project != nil {
		d.model.Open(*opt.Project)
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
	d.message = ui.Clipped("")
	d.welcome = d.welcomeContent()
	d.workspace = d.workspaceContent()
	d.workspace.Hide()
	d.more = ui.Button("Details", theme.InfoIcon(), func() { ui.Transcript(d.window, "Workspace", d.message.Text) })
	d.more.Hide()
	footer := container.NewBorder(nil, nil, nil, d.more, d.message)
	main := container.NewBorder(nil, footer, nil, nil, container.NewStack(d.welcome, d.workspace))
	w.SetPadded(false)
	w.SetContent(container.NewBorder(nil, nil, d.sidebar(), nil, inset(contentMargin, navMargin, main)))
	const windowWidth, windowHeight = 1160, 760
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
	return d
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
				if d.ctx.Err() != nil || d.paused {
					return
				}
				if inventory {
					d.model.RefreshInventory()
				}
				d.model.Refresh()
			})
		}
	}
}

const (
	navMargin     = 16
	contentMargin = 22
	sidebarWidth  = 204
)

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
	if m.InventoryHint == "" {
		d.listHint.Hide()
	} else {
		d.listHint.SetText(m.InventoryHint)
		d.listHint.Show()
	}
	d.list.Refresh()
	d.message.Importance = widget.MediumImportance
	d.more.Hide()
	if m.Busy == "" && m.Problem != "" {
		d.message.Importance = widget.DangerImportance
		d.more.Show()
	}
	d.message.SetText(cmp.Or(m.Busy, m.Problem, m.Notice))
	d.message.Refresh()
	if w.File == "" {
		return
	}
	d.welcome.Hide()
	d.workspace.Show()
	d.name.SetText(w.State.String())
	d.path.SetText(w.File)
	d.phase.Importance = widget.SuccessImportance
	if w.State.Phase == "failed" || w.State.Phase == "watch ended" {
		d.phase.Importance = widget.DangerImportance
	}
	d.phase.SetText(
		fmt.Sprintf(
			"%s    ·    %s    ·    %s",
			cmp.Or(w.State.Phase, "Not started"),
			cmp.Or(w.State.Cluster, "Auto runtime"),
			cmp.Or(w.State.Profile, "Default profile"),
		),
	)
	d.updateActions()
	d.updateRows()
	d.updateDetails()
}
