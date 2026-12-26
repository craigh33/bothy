// Package tui renders the interactive workspace dashboard and handles terminal input.
package tui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"golang.org/x/term"

	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/workspace"
)

type dashboard struct {
	snapshot

	editor                   *serviceEditor
	actions                  *actionPanel
	busy, actionError        string
	view                     pane
	picker, incomplete       bool
	choices                  []workspace.State
	cursor                   int
	help, paused, searching  bool
	filter, message, confirm string
	offset, start            int
	history                  map[string][]status.Usage
}

// Run starts the dashboard or opens the picker when no workspace was selected.
func Run(w workspace.Workspace) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("bothy ui needs a terminal, use bothy status for plain output")
	}
	if w.Owner != "" && w.State.Namespace == "" {
		cfg, err := config.Read(w.File, false)
		if err != nil {
			return err
		}
		w.State.Name = cfg.Name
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
			d.refresh = d.actions == nil && d.editor == nil && !d.picker && !d.paused && !d.help && d.pending == nil &&
				d.confirm == ""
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
	list, err := workspace.List(d.w.Home)
	if err != nil {
		return err
	}
	validID := regexp.MustCompile("^bothy-[a-f0-9]{12}$")
	d.choices = nil
	d.incomplete = list.Unreadable != nil
	for _, choice := range list.States {
		if validID.MatchString(choice.Namespace) {
			d.choices = append(d.choices, choice)
		}
	}
	slices.SortFunc(d.choices, func(a, b workspace.State) int { return strings.Compare(a.String(), b.String()) })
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
		if d.pasting {
			return nil
		}
		if e.Key() == tcell.KeyCtrlC {
			d.quit = true
			return nil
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
		case d.actions != nil:
			d.chooseAction(key)
		case d.help:
			d.help = false
		case d.picker:
			d.pick(key)
		case d.editor != nil:
			d.editServices(key)
		default:
			return d.handleKey(ctx, e, key)
		}
	}
	return nil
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
		d.cursor = min(d.cursor+1, max(0, len(d.choices)-1))
	case 'k':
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
		d.w = workspace.Workspace{Home: d.w.Home, File: s.Path, State: s}
		d.w.Owner = strings.TrimPrefix(s.Namespace, "bothy-")
		d.w.Namespace = s.Namespace
		d.w.DataDir = filepath.Join(d.w.Home, "stacks", d.w.Owner)
		d.w.StatePath = filepath.Join(d.w.DataDir, "state.json")
		d.dashboard = dashboard{snapshot: snapshot{state: s}, history: map[string][]status.Usage{}}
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
	case 'a':
		d.openActions()
	case 't':
		d.openServices()
	case '?':
		d.help = true
	case 'w':
		d.picker = true
		d.refresh = true
	case ' ':
		d.paused = !d.paused
		d.refresh = !d.paused
	case '/':
		d.searching = true
	case 's', 'd', 'b', 'p', 'r', 'L':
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
		_, height := d.screen.Size()
		page := max(1, height/3)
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

func (d *dashboardSession) command(ctx context.Context, key rune, selected string) error {
	if strings.HasPrefix(selected, "-") {
		d.message = "Invalid service name."
		return nil
	}
	const use = "use"
	args := map[rune][]string{
		's': {"shell"}, 'd': {"db", "connect", "--service"},
		'b': {use, "local"}, 'p': {use, "published"},
		'r': {"restart"}, 'L': {"logs"},
	}[key]
	if len(args) == 0 {
		return nil
	}
	if key == 'd' && (d.rows[d.index].Source != addonSource ||
		!slices.Contains([]string{"postgres", "mysql", "postgis"}, selected)) {
		d.message = "Select a database add-on first."
		return nil
	}
	if args[0] == use && !slices.Contains(d.state.Projects, selected) {
		d.message = "Select an application first."
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	d.cancelRefresh()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Args = append(cmd.Args, selected, "-w", d.w.Owner)
	if args[0] == use {
		out, runErr := cmd.CombinedOutput()
		d.message = strings.TrimSpace(string(out))
		if runErr != nil && d.message == "" {
			d.message = runErr.Error()
		}
		d.refresh = true
		return nil
	}
	if err = d.screen.Suspend(); err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	d.message = selected + " · " + strings.TrimSuffix(strings.Join(args, " "), " --service")
	// Ctrl-C ends a foreground log stream and returns to the dashboard.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	err = cmd.Run()
	signal.Stop(interrupts)
	interrupted := key == 'L' && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == -1
	if err != nil && !interrupted {
		d.message += " failed"
	} else {
		d.message += " complete"
	}
	if err = d.screen.Resume(); err != nil {
		return err
	}
	d.screen.EnablePaste()
	d.refresh = true
	return nil
}
