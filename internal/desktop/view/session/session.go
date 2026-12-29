//go:build desktop

// Package session renders live logs, database consoles and service shells.
package session

import (
	"context"
	"image/color"
	"strings"
	"sync"
	"time"

	"github.com/craigh33/bothy/internal/desktop/i18n"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/fyne-io/terminal"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/platform"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/session"
)

// Group waits for child processes to be reaped on application shutdown.
type Group struct{ sync.WaitGroup }

type sessionClient interface {
	Run(context.Context, app.Plan, app.RunOptions) (app.Result, error)
}

// OpenSession attaches a window to one validated interactive command.
func (s *Group) OpenSession(
	ctx context.Context,
	client sessionClient,
	plan app.Plan,
	tool app.Tool,
	target string,
) {
	ctx, cancel := context.WithCancel(ctx)
	title := i18n.T(tool.Title) + " · " + plan.Value(app.Service)
	if db := plan.Value("database"); db != "" {
		title += " / " + db
	}
	window := fyne.CurrentApp().NewWindow(title + " · " + target)
	window.SetOnClosed(cancel)
	const width, height = 920, 580
	window.Resize(fyne.NewSize(width, height))
	status := widget.NewLabel(i18n.T("Connecting…"))
	status.Truncation = fyne.TextTruncateEllipsis
	header := widget.NewLabelWithStyle(target, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	header.Truncation = fyne.TextTruncateEllipsis
	closeButton := widget.NewButtonWithIcon(i18n.T("Close"), theme.WindowCloseIcon(), window.Close)
	controls := container.NewHBox(closeButton)
	var session platform.Session
	var body fyne.CanvasObject
	var focus *terminal.Terminal
	var logs *logPanel
	if tool.ID == app.Follow {
		logs = newLogPanel()
		session.Logs = &logs.tail
		body = logs.list
		controls = container.NewHBox(logs.pause, logs.copyLogs, closeButton)
		logs.status = status
	} else {
		focus, session = newSessionTerminal(ctx, status)
		body = container.NewThemeOverride(focus, terminalTheme{theme.DefaultTheme()})
	}
	footer := container.NewBorder(nil, nil, nil, controls, status)
	window.SetContent(container.NewBorder(header, footer, nil, nil, body))
	window.Show()
	if focus != nil {
		window.Canvas().Focus(focus)
	}
	s.Add(1)
	go func() {
		done := make(chan struct{})
		if logs != nil {
			go logs.follow(ctx, done)
		}
		_, err := client.Run(ctx, plan, app.RunOptions{Interactive: session.Run})
		close(done)
		s.Done()
		if ctx.Err() != nil {
			return
		}
		fyne.Do(func() {
			if ctx.Err() != nil {
				return
			}
			if logs != nil {
				logs.refresh()
			}
			if err != nil {
				status.SetText(err.Error())
				status.Importance = widget.DangerImportance
				status.Refresh()
			} else {
				status.SetText(i18n.T("Session ended"))
			}
		})
	}()
}

// Terminal uses the widget text size for glyphs and the PTY cell geometry.
type terminalTheme struct{ fyne.Theme }

func (terminalTheme) Size(name fyne.ThemeSizeName) float32 {
	active := fyne.CurrentApp().Settings().Theme()
	if name == theme.SizeNameText {
		if size := active.Size(ui.SizeNameCode); size > 0 {
			return size
		}
	}
	return active.Size(name)
}

func (terminalTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	return fyne.CurrentApp().Settings().Theme().Color(name, variant)
}

func newSessionTerminal(ctx context.Context, status *widget.Label) (*terminal.Terminal, platform.Session) {
	term := terminal.New()
	const resizeQueue = 16
	sizes := make(chan terminal.Config, resizeQueue)
	term.AddListener(sizes)
	session := platform.Session{Connect: func(tty *platform.Terminal) error {
		go func() {
			for size := range sizes {
				_ = tty.Resize(size.Rows, size.Columns)
			}
		}()
		defer term.RemoveListener(sizes)
		// The terminal waits on Fyne while laying out the grid. Process cleanup
		// must also work after the window's event loop stops.
		done := make(chan error, 1)
		go func() {
			fyne.Do(func() {
				if ctx.Err() == nil {
					status.SetText(i18n.T("Connected"))
				}
			})
			done <- term.RunWithConnection(tty, tty)
		}()
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			term.Close()
			return nil
		}
	}}
	return term, session
}

type logPanel struct {
	tail            viewmodel.LogTail
	rows            []string
	list            *widget.List
	pause, copyLogs *widget.Button
	paused          bool
	status          *widget.Label
	bottom          float32
}

func newLogPanel() *logPanel {
	p := &logPanel{}
	p.list = ui.OutputList(&p.rows, true)
	p.copyLogs = widget.NewButtonWithIcon(i18n.T("Copy logs"), theme.ContentCopyIcon(), func() {
		fyne.CurrentApp().Clipboard().SetContent(strings.Join(p.rows, "\n"))
	})
	p.copyLogs.Disable()
	p.pause = widget.NewButtonWithIcon(i18n.T("Pause"), theme.MediaPauseIcon(), func() {
		p.paused = !p.paused
		if p.paused {
			p.pause.SetText(i18n.T("Resume"))
			p.pause.SetIcon(theme.MediaPlayIcon())
			return
		}
		p.pause.SetText(i18n.T("Pause"))
		p.pause.SetIcon(theme.MediaPauseIcon())
		p.bottom = 0
		p.refresh()
		p.list.ScrollToBottom()
		p.bottom = p.list.GetScrollOffset()
	})
	return p
}

func (p *logPanel) follow(ctx context.Context, done <-chan struct{}) {
	const interval = 200 * time.Millisecond
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-tick.C:
			fyne.DoAndWait(func() {
				if ctx.Err() == nil {
					p.refresh()
				}
			})
		}
	}
}

func (p *logPanel) refresh() {
	if p.paused {
		return
	}
	if p.list.GetScrollOffset() < p.bottom {
		p.paused = true
		p.pause.SetText(i18n.T("Jump to latest"))
		p.pause.SetIcon(theme.MediaPlayIcon())
		return
	}
	if rows := p.tail.Snapshot(); rows != nil {
		if p.status != nil && len(p.rows) == 0 {
			p.status.SetText(i18n.T("Following logs"))
		}
		p.rows = rows
		p.list.Refresh()
		p.list.ScrollToBottom()
		p.bottom = p.list.GetScrollOffset()
		p.copyLogs.Enable()
	}
}
