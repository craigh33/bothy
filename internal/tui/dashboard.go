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

	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/workspace"
)

type dashboard struct {
	snapshot
	view                     pane
	picker                   bool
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
	d := dashboard{snapshot: snapshot{state: w.State}, picker: w.Owner == "", history: map[string][]status.Usage{}}
	var pending <-chan snapshot
	var cancel context.CancelFunc
	defer func() {
		if cancel != nil {
			cancel()
		}
	}()
	validID := regexp.MustCompile("^bothy-[a-f0-9]{12}$")
	pasting, refresh := false, true
	for {
		selected := ""
		if len(d.rows) > 0 {
			selected = d.rows[d.index].Name
		}
		if refresh {
			refresh = false
			if cancel != nil {
				cancel()
				pending = nil
			}
			if d.picker {
				states, err := workspace.List(w.Home)
				if err != nil {
					return err
				}
				d.choices = nil
				for _, choice := range states {
					if validID.MatchString(choice.Namespace) {
						d.choices = append(d.choices, choice)
					}
				}
				slices.SortFunc(d.choices, func(a, b workspace.State) int { return strings.Compare(a.String(), b.String()) })
				d.cursor = max(
					0,
					slices.IndexFunc(d.choices, func(s workspace.State) bool { return s.Namespace == w.Namespace }),
				)
			} else {
				out := make(chan snapshot, 1)
				pending = out
				ctx, finish := context.WithTimeout(lifetime, 8*time.Second)
				cancel = finish
				go func(ws workspace.Workspace, target string, view pane) {
					defer finish()
					out <- inspect(ctx, ws, target, view)
				}(w, selected, d.view)
			}
		}
		d.draw(screen)
		select {
		case <-lifetime.Done():
			return nil
		case <-tick.C:
			if !d.picker && !d.paused && !d.help && pending == nil && d.confirm == "" {
				refresh = true
			}
		case result := <-pending:
			cancel()
			pending = nil
			if result.err != nil {
				d.err = result.err
				continue
			}
			d.snapshot = result
			if d.view == metrics {
				for _, row := range d.rows {
					if row.Usage != nil {
						history := d.history[row.Name]
						d.history[row.Name] = append(history[max(0, len(history)-59):], *row.Usage)
					}
				}
			}
		case event, ok := <-input:
			if !ok {
				return nil
			}
			switch e := event.(type) {
			case *tcell.EventResize:
				screen.Sync()
			case *tcell.EventPaste:
				pasting = e.Start()
			case *tcell.EventKey:
				if pasting {
					continue
				}
				key := e.Rune()
				switch e.Key() {
				case tcell.KeyCtrlC:
					return nil
				case tcell.KeyEsc:
					key = 27
				case tcell.KeyEnter:
					key = '\r'
				case tcell.KeyUp:
					key = 'k'
				case tcell.KeyDown:
					key = 'j'
				case tcell.KeyRight, tcell.KeyTab:
					key = ']'
				case tcell.KeyLeft, tcell.KeyBacktab:
					key = '['
				}
				if d.searching {
					switch e.Key() {
					case tcell.KeyEscape:
						d.filter = ""
						d.searching = false
					case tcell.KeyEnter:
						d.searching = false
					case tcell.KeyBackspace, tcell.KeyBackspace2:
						if q := []rune(d.filter); len(q) > 0 {
							d.filter = string(q[:len(q)-1])
						}
					case tcell.KeyRune:
						if len(d.filter) < 128 {
							d.filter += string(e.Rune())
						}
					}
					d.offset = -1
					continue
				}
				if key == 'q' {
					return nil
				}
				if d.help {
					d.help = false
					continue
				}
				if d.picker {
					switch key {
					case 'j':
						d.cursor = min(d.cursor+1, max(0, len(d.choices)-1))
					case 'k':
						d.cursor = max(0, d.cursor-1)
					case 'w', 27:
						if w.Owner == "" {
							return nil
						}
						d.picker = false
						refresh = true
					case '\r':
						if len(d.choices) == 0 {
							continue
						}
						s := d.choices[d.cursor]
						w.Owner = strings.TrimPrefix(s.Namespace, "bothy-")
						w.Namespace = s.Namespace
						w.StatePath = filepath.Join(w.Home, "stacks", w.Owner, "state.json")
						d = dashboard{snapshot: snapshot{state: s}, history: map[string][]status.Usage{}}
						refresh = true
					}
					continue
				}
				if d.confirm != "" {
					confirmed := key == 'y' && d.confirm == selected
					d.confirm = ""
					if !confirmed {
						continue
					}
					key = 'r'
				} else if key == 'r' && selected != "" && d.err == nil {
					if cancel != nil {
						cancel()
						pending = nil
					}
					d.confirm = selected
					continue
				}
				d.message = ""
				switch e.Key() {
				case tcell.KeyPgUp, tcell.KeyPgDn, tcell.KeyHome, tcell.KeyEnd:
					_, height := screen.Size()
					switch e.Key() {
					case tcell.KeyPgUp:
						d.offset = max(0, d.start-max(1, height/3))
					case tcell.KeyPgDn:
						d.offset = d.start + max(1, height/3)
					case tcell.KeyHome:
						d.offset = 0
					case tcell.KeyEnd:
						d.offset = 1 << 20
					}
					continue
				}
				switch key {
				case '?':
					d.help = true
				case 'w':
					d.picker = true
					refresh = true
				case ' ':
					d.paused = !d.paused
					refresh = !d.paused
				case '/':
					d.searching = true
				case 27:
					if d.filter != "" {
						d.filter = ""
						d.offset = -1
						continue
					}
					d.view = overview
					refresh = true
				case 'j', 'k':
					if len(d.rows) == 0 {
						continue
					}
					if key == 'j' {
						d.index = min(len(d.rows)-1, d.index+1)
					} else {
						d.index = max(0, d.index-1)
					}
					if selected == d.rows[d.index].Name {
						continue
					}
					refresh = true
				case '1', '2', '3', '4', '5', 'l', 'v', 'e', 'E', 'm', 'g', '[', ']', '\r':
					switch key {
					case ']':
						d.view = (d.view + 1) % (grafana + 1)
					case '[':
						d.view = (min(d.view, grafana) + grafana) % (grafana + 1)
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
						d.view = overview
					}
					refresh = true
				case 's', 'd', 'b', 'p', 'r', 'L':
					if selected == "" || d.err != nil {
						continue
					}
					args := map[rune][]string{'s': {"shell"}, 'd': {"db", "connect", "--service"}, 'b': {"use", "local"}, 'p': {"use", "published"}, 'r': {"restart"}, 'L': {"logs"}}[key]
					if key == 'd' &&
						(d.rows[d.index].Source != "add-on" || !slices.Contains([]string{"postgres", "mysql", "postgis"}, selected)) {
						d.message = "Select a database add-on first."
						continue
					}
					if args[0] == "use" && !slices.Contains(d.state.Projects, selected) {
						d.message = "Select an application first."
						continue
					}
					if cancel != nil {
						cancel()
						pending = nil
					}
					if err = screen.Suspend(); err != nil {
						return err
					}
					cmd := exec.Command(exe, append(args, selected, "-w", w.Owner)...)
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
					if err = screen.Resume(); err != nil {
						return err
					}
					screen.EnablePaste()
					refresh = true
				}
				if refresh {
					d.lines = nil
					d.offset = -1
					d.filter = ""
					d.detailErr = nil
					d.updated = time.Time{}
				}
			}
		}
	}
}
