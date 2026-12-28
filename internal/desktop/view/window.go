//go:build desktop

package view

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/viewmodel"
	"github.com/craigh33/bothy/internal/workspace"
)

// Options controls startup of the main window.
type Options struct {
	Project *workspace.Workspace
	Version string
	Smoke   bool
}

type dashboard struct {
	sessions               sessionGroup
	ctx                    context.Context
	window                 fyne.Window
	client                 app.Client
	model                  *viewmodel.Workspace
	version                string
	workspaces             []workspace.State
	list                   *widget.List
	listHint               *widget.Label
	loading, paused        bool
	welcome, workspace     fyne.CanvasObject
	message                *widget.Label
	more                   *widget.Button
	name, phase, path      *widget.Label
	actions                []*widget.Button
	apply, discard, launch *widget.Button
	rows                   []viewmodel.Row
	table                  *widget.List
	selected, summary      *widget.Label
	details                detailPanel
}

// Run owns the graphical event loop. Closing the app stops reads and terminal
// sessions. Detached Bothy workers remain available to all clients.
func Run(gui fyne.App, client app.Client, opt Options) error {
	gui.Settings().SetTheme(bothyTheme{theme.DefaultTheme()})
	gui.SetIcon(fyne.NewStaticResource("Icon.png", icon))
	ctx, cancel := context.WithCancel(context.Background())
	w := gui.NewWindow("Bothy")
	w.SetMaster()
	w.SetOnClosed(cancel)
	d := newDashboard(ctx, w, client, opt.Version)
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
	d.loadInventory()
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
	d := &dashboard{ctx: ctx, client: client, window: w, version: version}
	d.model = viewmodel.NewWorkspace(client, fyne.Do, d.render)
	d.message = clipped("")
	d.welcome = d.welcomeContent()
	d.workspace = d.workspaceContent()
	d.workspace.Hide()
	d.more = button("Details", theme.InfoIcon(), func() { d.transcript("Workspace", d.message.Text) })
	d.more.Hide()
	footer := container.NewBorder(nil, nil, nil, d.more, d.message)
	main := container.NewBorder(nil, footer, nil, nil, container.NewStack(d.welcome, d.workspace))
	w.SetPadded(false)
	w.SetContent(container.NewBorder(nil, nil, d.sidebar(), nil, inset(contentMargin, navMargin, main)))
	const windowWidth, windowHeight = 1160, 760
	w.Resize(fyne.NewSize(windowWidth, windowHeight))
	w.CenterOnScreen()
	for _, binding := range []struct {
		key fyne.KeyName
		id  string
	}{{fyne.KeyK, ""}, {fyne.KeyO, app.OpenProject}, {fyne.KeyN, app.Init}} {
		shortcut := &desktop.CustomShortcut{KeyName: binding.key, Modifier: fyne.KeyModifierShortcutDefault}
		w.Canvas().AddShortcut(shortcut, func(fyne.Shortcut) {
			if w.Canvas().Overlays().Top() == nil {
				d.tools(binding.id)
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
					d.loadInventory()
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

func (d *dashboard) sidebar() fyne.CanvasObject {
	logo := canvas.NewImageFromResource(fyne.NewStaticResource("Icon.png", icon))
	const logoSize = 48
	logo.SetMinSize(fyne.NewSquareSize(logoSize))
	logo.FillMode = canvas.ImageFillContain
	brand := container.NewHBox(logo, container.NewCenter(heading("Bothy", logoSize/2, cream)))
	tools := widget.NewButtonWithIcon("All tools", theme.SearchIcon(), func() { d.tools("") })
	open := button("Open project", theme.FolderOpenIcon(), func() { d.tools(app.OpenProject) })
	create := button("New project", theme.ContentAddIcon(), func() { d.tools(app.Init) })
	open.Alignment = widget.ButtonAlignLeading
	create.Alignment = widget.ButtonAlignLeading
	head := container.NewVBox(
		space(sidebarWidth, 2),
		brand,
		space(0, gap),
		tools,
		open,
		create,
		widget.NewSeparator(),
		container.NewBorder(
			nil,
			nil,
			nil,
			button("", theme.ViewRefreshIcon(), d.loadInventory),
			heading("WORKSPACES", theme.CaptionTextSize(), soft),
		),
	)
	d.listHint = clipped("Open a project to begin.")
	d.listHint.Wrapping = fyne.TextWrapWord
	d.listHint.Truncation = fyne.TextTruncateOff
	d.list = itemList(func() int { return len(d.workspaces) }, func() (fyne.CanvasObject, func(int)) {
		name, info := clipped(""), clipped("")
		name.TextStyle.Bold = true
		info.SizeName = theme.SizeNameCaptionText
		return container.New(layout.NewCustomPaddedVBoxLayout(-10), name, info), func(i int) {
			s := d.workspaces[i]
			name.Importance = widget.MediumImportance
			if s.Namespace == d.model.Current.Namespace {
				name.Importance = widget.SuccessImportance
			}
			name.SetText(s.String())
			name.Refresh()
			info.SetText(s.Phase + "  ·  " + s.Namespace)
		}
	})
	d.list.OnSelected = func(i int) {
		d.list.UnselectAll()
		if i < 0 || i >= len(d.workspaces) {
			return
		}
		s := d.workspaces[i]
		d.model.Open(workspace.Workspace{Home: d.client.Home, File: s.Path, State: s})
	}
	docs := button(
		"Documentation",
		theme.HelpIcon(),
		func() { d.browse("https://github.com/craigh33/bothy/blob/main/docs/README.md") },
	)
	docs.Alignment = widget.ButtonAlignLeading
	bottom := container.NewVBox(widget.NewSeparator(), docs, clipped("Bothy   ·   "+d.version))
	nav := container.NewBorder(head, bottom, nil, nil, container.NewBorder(d.listHint, nil, nil, nil, d.list))
	return container.NewStack(canvas.NewRectangle(panel), inset(navMargin, navMargin, nav))
}

func (d *dashboard) loadInventory() {
	if d.loading {
		return
	}
	d.loading = true
	go func() {
		items, incomplete, err := app.Workspaces(d.client.Home)
		fyne.Do(func() {
			if d.ctx.Err() != nil {
				return
			}
			d.loading = false
			d.listHint.Show()
			switch {
			case err != nil:
				d.listHint.SetText(err.Error())
				return
			case incomplete:
				d.listHint.SetText("Some workspace files are unreadable.")
			case len(items) == 0:
				d.listHint.SetText("No saved workspaces yet.")
			default:
				d.listHint.Hide()
			}
			d.workspaces = items
			d.list.Refresh()
		})
	}()
}

func (d *dashboard) welcomeContent() fyne.CanvasObject {
	banner := canvas.NewImageFromResource(fyne.NewStaticResource("landscape.svg", landscape))
	banner.FillMode = canvas.ImageFillCover
	const bannerWidth, bannerHeight = 440, 204
	banner.SetMinSize(fyne.NewSize(bannerWidth, bannerHeight))
	const welcomeTitle = 27
	intro := heading("Your development workspaces", welcomeTitle, cream)
	lead := widget.NewLabel("Open a bothy.yaml file or create one from a Dockerfile, image or Compose project.")
	lead.Wrapping = fyne.TextWrapWord
	open := widget.NewButtonWithIcon("Open project", theme.FolderOpenIcon(), func() { d.tools(app.OpenProject) })
	open.Importance = widget.HighImportance
	create := widget.NewButtonWithIcon("New project", theme.ContentAddIcon(), func() { d.tools(app.Init) })
	quick := container.NewGridWithColumns(
		2,
		d.card("Runtimes", "Compare Kubernetes targets and image support.", "providers", theme.ComputerIcon()),
		d.card("Add-ons", "Explore databases, queues and cloud emulators.", "addons", theme.StorageIcon()),
	)
	return container.NewVScroll(
		container.NewVBox(
			space(0, gap),
			banner,
			space(0, sectionPadding),
			inset(gap, 0, intro),
			lead,
			inset(gap, 0, container.NewHBox(open, create)),
			space(0, sectionPadding),
			quick,
		),
	)
}

func (d *dashboard) card(title, help, id string, res fyne.Resource) fyne.CanvasObject {
	hint := widget.NewLabel(help)
	hint.Wrapping = fyne.TextWrapWord
	return surface(
		container.NewVBox(
			container.NewBorder(
				nil,
				nil,
				widget.NewIcon(res),
				button("", theme.NavigateNextIcon(), func() { d.tools(id) }),
				widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			),
			hint,
		),
	)
}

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
	d.message.Importance = widget.MediumImportance
	d.more.Hide()
	if m.Busy == "" && m.Problem != "" {
		d.message.Importance = widget.DangerImportance
		d.more.Show()
	}
	var hint string
	if w.File != "" {
		hint = "Tick services to run. Use the undo arrow to restore the project default."
	}
	d.message.SetText(cmp.Or(m.Busy, m.Problem, m.Notice, hint))
	d.message.Refresh()
	if w.File == "" {
		return
	}
	d.welcome.Hide()
	d.workspace.Show()
	d.list.Refresh()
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
