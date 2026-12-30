// Package tui renders the interactive workspace dashboard and handles terminal input.
package tui

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"golang.org/x/term"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

type dashboard struct {
	snapshot

	tools *toolsPanel

	editor                      *serviceEditor
	actions                     *actionPanel
	busy, actionError           string
	view                        pane
	picker, incomplete, console bool
	choices                     []workspace.State
	cursor                      int
	help, paused, searching     bool
	filter, message, confirm    string
	offset, start, page         int
	history                     map[string][]status.Usage
}

// Run starts the dashboard or opens the picker when no workspace was selected.
func Run(w workspace.Workspace) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("bothy ui needs a terminal, use bothy status for plain output")
	}
	if w.Owner != "" && w.State.Namespace == "" {
		opened, err := app.Project(w.Home, w.File, w.State.Environment)
		if err != nil {
			return err
		}
		w = opened
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	screen, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err = screen.Init(); err != nil {
		return err
	}
	defer screen.Fini()
	screen.EnablePaste()
	lifetime, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	input := make(chan tcell.Event)
	go screen.ChannelEvents(input, lifetime.Done())
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	session := dashboardSession{
		broker: sharing.Platform(),
		client: app.Client{Binary: exe, Home: w.Home},
		dashboard: dashboard{
			snapshot: snapshot{state: w.State},
			picker:   w.Owner == "",
			history:  map[string][]status.Usage{},
		},
		w:       w,
		screen:  screen,
		refresh: true,
	}
	if w.Owner != "" && w.State.Namespace == "" {
		session.openServices()
	}
	defer session.cancelRefresh()
	return session.run(lifetime, input, tick.C)
}

type dashboardSession struct {
	dashboard

	broker                 sharing.Broker
	client                 app.Client
	toolDone               <-chan toolResult
	stopTool               context.CancelFunc
	w                      workspace.Workspace
	screen                 tcell.Screen
	pending                <-chan snapshot
	actionDone             <-chan actionResult
	cancel                 context.CancelFunc
	refresh, pasting, quit bool
}

func (d *dashboardSession) run(ctx context.Context, input <-chan tcell.Event, ticks <-chan time.Time) error {
	for !d.quit {
		if d.refresh {
			if err := d.requestRefresh(ctx); err != nil {
				return err
			}
		}
		d.draw(d.screen)
		select {
		case <-ctx.Done():
			return nil
		case <-ticks:
			d.refresh = d.tools == nil && d.actions == nil && d.editor == nil && !d.picker && !d.paused && !d.help &&
				d.pending == nil &&
				d.confirm == ""
		case result := <-d.toolDone:
			d.finishTool(result)
		case result := <-d.actionDone:
			d.finishAction(result)
		case result := <-d.pending:
			d.cancelRefresh()
			d.update(result)
		case event, ok := <-input:
			if !ok {
				return nil
			}
			if err := d.handleEvent(ctx, event); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *dashboardSession) cancelRefresh() {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
		d.pending = nil
	}
}

func (d *dashboardSession) requestRefresh(ctx context.Context) error {
	const readTimeout = 8 * time.Second
	d.refresh = false
	d.cancelRefresh()
	if d.picker {
		return d.loadChoices()
	}
	out := make(chan snapshot, 1)
	ctx, finish := context.WithTimeout(ctx, readTimeout)
	d.pending = out
	d.cancel = finish
	go func(ws workspace.Workspace, target string, view pane) {
		defer finish()
		out <- inspect(ctx, ws, target, view)
	}(d.w, d.selected(), d.view)
	return nil
}

func (d *dashboardSession) loadChoices() error {
	var err error
	d.choices, d.incomplete, err = app.Workspaces(d.w.Home)
	if err != nil {
		return err
	}
	d.cursor = max(0, slices.IndexFunc(d.choices, func(s workspace.State) bool { return s.Namespace == d.w.Namespace }))
	return nil
}

func (d *dashboard) selected() string {
	if len(d.rows) == 0 {
		return ""
	}
	return d.rows[d.index].Name
}

func (d *dashboard) update(result snapshot) {
	const historySize = 60
	if result.state.Phase == "failed" && d.state.Phase != "failed" && d.busy == "" {
		d.message = "Launch failed. Press E for warnings."
	}
	if result.err != nil {
		d.serviceSummary = result.serviceSummary
		d.err = result.err
		return
	}
	d.snapshot = result
	if d.view != metrics {
		return
	}
	for _, row := range d.rows {
		if row.Usage != nil {
			history := d.history[row.Name]
			d.history[row.Name] = append(history[max(0, len(history)-historySize+1):], *row.Usage)
		}
	}
}

func (d *dashboardSession) handleEvent(ctx context.Context, event tcell.Event) error {
	switch e := event.(type) {
	case *tcell.EventResize:
		d.screen.Sync()
	case *tcell.EventPaste:
		d.pasting = e.Start()
	case *tcell.EventKey:
		if d.pasting && d.tools == nil {
			return nil
		}
		if d.screen != nil && tooSmall(d.screen.Size()) {
			if !d.pasting && (e.Key() == tcell.KeyCtrlC || e.Rune() == 'q') {
				d.quit = true
			}
			return nil
		}
		if e.Key() == tcell.KeyCtrlC && !d.pasting {
			d.quit = true
			return nil
		}
		return d.dispatch(ctx, e)
	}
	return nil
}

func (d *dashboardSession) dispatch(ctx context.Context, e *tcell.EventKey) error {
	if d.tools != nil {
		err := d.handleTools(ctx, e)
		if err != nil && d.tools != nil {
			d.tools.problem = err.Error()
			err = nil
		}
		return err
	}
	if d.searching {
		d.editFilter(e)
		return nil
	}
	key := shortcut(e)
	switch {
	case key == 'q':
		d.quit = true
	case d.actionError != "":
		d.actionError = ""
	case d.busy != "":
		return nil
	case (key == ':' || e.Key() == tcell.KeyCtrlP) && d.confirm == "" && !d.help && (d.actions == nil || !d.actions.confirm):
		d.openTools()
	case d.actions != nil:
		d.chooseAction(key)
	case d.help:
		d.help = false
	case d.confirm == "" && d.navigatePage(e.Key()):
		return nil
	case d.picker && key == '?':
		d.help = true
	case d.picker:
		d.pick(key)
	case d.editor != nil:
		d.editServices(key)
	default:
		return d.handleKey(ctx, e, key)
	}
	return nil
}

// navigatePage changes the layout without discarding an edit or changing the active workspace.
func (d *dashboardSession) navigatePage(key tcell.Key) bool {
	if key != tcell.KeyF1 && key != tcell.KeyF2 && key != tcell.KeyF3 {
		return false
	}
	if d.editor != nil && d.editor.Changed() {
		d.editor.problem = saveFirst
		return true
	}
	if key != tcell.KeyF2 && d.w.Owner == "" {
		d.message = "Open a workspace first."
		return true
	}
	d.message = ""
	d.editor = nil
	d.picker = key == tcell.KeyF2
	if !d.picker {
		d.console = key == tcell.KeyF3
	}
	d.refresh = d.picker || !d.paused
	return true
}

func shortcut(e *tcell.EventKey) rune {
	switch key := e.Key(); {
	case key == tcell.KeyEscape:
		return '\x1b'
	case key == tcell.KeyEnter:
		return '\r'
	case key == tcell.KeyUp:
		return 'k'
	case key == tcell.KeyDown:
		return 'j'
	case slices.Contains([]tcell.Key{tcell.KeyRight, tcell.KeyTab}, key):
		return ']'
	case slices.Contains([]tcell.Key{tcell.KeyLeft, tcell.KeyBacktab}, key):
		return '['
	default:
		return e.Rune()
	}
}

func (d *dashboard) editFilter(e *tcell.EventKey) {
	const maxFilterBytes = 128
	switch key := e.Key(); {
	case key == tcell.KeyEscape:
		d.filter = ""
		d.searching = false
	case key == tcell.KeyEnter:
		d.searching = false
	case key == tcell.KeyBackspace || key == tcell.KeyBackspace2:
		if q := []rune(d.filter); len(q) > 0 {
			d.filter = string(q[:len(q)-1])
		}
	case key == tcell.KeyRune && len(d.filter) < maxFilterBytes:
		d.filter += string(e.Rune())
	}
	d.offset = -1
}

func (d *dashboardSession) pick(key rune) {
	switch key {
	case 'j':
		d.message = ""
		d.cursor = min(d.cursor+1, max(0, len(d.choices)-1))
	case 'k':
		d.message = ""
		d.cursor = max(0, d.cursor-1)
	case 'w', '\x1b':
		if d.w.Owner == "" {
			d.quit = true
			return
		}
		d.picker = false
		d.refresh = true
	case '\r':
		if len(d.choices) == 0 {
			return
		}
		s := d.choices[d.cursor]
		w, err := app.Open(workspace.Workspace{Home: d.w.Home, File: s.Path, State: s})
		if err != nil {
			d.message = err.Error()
			return
		}
		d.w = w
		d.dashboard = dashboard{snapshot: snapshot{state: w.State}, history: map[string][]status.Usage{}}
		d.refresh = true
	}
}

func (d *dashboardSession) handleKey(ctx context.Context, e *tcell.EventKey, key rune) error {
	selected := d.selected()
	if d.confirm != "" {
		confirmed := key == 'y' && d.confirm == selected
		d.confirm = ""
		if !confirmed {
			return nil
		}
		key = 'r'
	} else if key == 'r' && selected != "" && d.err == nil {
		d.cancelRefresh()
		d.confirm = selected
		return nil
	}
	d.message = ""
	if d.scroll(e.Key()) {
		return nil
	}
	switch key {
	case 'o':
		d.reviewPreview(selected)
	case 'a':
		d.openActions()
	case 't':
		d.openServices()
	case '?':
		d.help = true
	case 'w':
		d.navigatePage(tcell.KeyF2)
		return nil
	case ' ':
		d.paused = !d.paused
		d.refresh = !d.paused
	case '/':
		d.searching = true
	case 's', 'd', 'b', 'p', 'u', 'r', 'L':
		if d.err == nil && selected != "" {
			if err := d.command(ctx, key, selected); err != nil {
				return err
			}
		}
	default:
		d.refresh = d.navigate(key)
	}
	if d.refresh {
		d.lines = nil
		d.offset = -1
		d.filter = ""
		d.detailErr = nil
		d.updated = time.Time{}
	}
	return nil
}

func (d *dashboardSession) scroll(key tcell.Key) bool {
	const endOffset = 1 << 20
	switch {
	case slices.Contains([]tcell.Key{tcell.KeyPgUp, tcell.KeyPgDn}, key):
		page := max(1, d.page)
		if key == tcell.KeyPgUp {
			d.offset = max(0, d.start-page)
		} else {
			d.offset = d.start + page
		}
	case key == tcell.KeyHome:
		d.offset = 0
	case key == tcell.KeyEnd:
		d.offset = endOffset
	default:
		return false
	}
	return true
}

func (d *dashboard) navigate(key rune) bool {
	switch key {
	case '\x1b':
		if d.filter != "" {
			d.filter = ""
			d.offset = -1
			return false
		}
		d.view = overview
	case 'j', 'k':
		if len(d.rows) == 0 {
			return false
		}
		selected := d.selected()
		if key == 'j' {
			d.index = min(len(d.rows)-1, d.index+1)
		} else {
			d.index = max(0, d.index-1)
		}
		return selected != d.selected()
	case ']':
		d.view = (d.view + 1) % (grafana + 1)
	case '[':
		d.view = (min(d.view, grafana) + grafana) % (grafana + 1)
	case '1', '\r':
		d.view = overview
	case 'l', '2':
		d.view = logs
	case 'v':
		d.view = previous
	case 'e', '3':
		d.view = events
	case 'E':
		d.view = warnings
	case 'm', '4':
		d.view = metrics
	case 'g', '5':
		d.view = grafana
	default:
		return false
	}
	return true
}
