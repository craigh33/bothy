package tui

import (
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

type actionPanel struct {
	state    workspace.State
	selected rune
	confirm  bool
	problem  string
}

func (a *actionPanel) watching() bool {
	return a.state.Allows(workspace.Unwatch)
}

func (a *actionPanel) action(key rune) string {
	switch key {
	case 's':
		return workspace.Start
	case 'x':
		return workspace.Stop
	case 'r':
		return workspace.Restart
	case 'c':
		if a.watching() {
			return workspace.Unwatch
		}
		return workspace.Watch
	}
	return ""
}

func (a *actionPanel) available(key rune) bool {
	return a.state.Allows(a.action(key))
}

func (d *dashboardSession) openActions() {
	w, err := app.Open(d.w)
	if err != nil {
		d.message = err.Error()
		return
	}
	d.cancelRefresh()
	d.refresh = false
	d.actions = &actionPanel{state: w.State, selected: 's'}
	if !d.actions.available('s') {
		d.actions.selected = 'x'
	}
}

func (d *dashboardSession) chooseAction(key rune) {
	a := d.actions
	a.problem = ""
	if a.confirm {
		a.confirm = false
		if key == 'y' {
			d.startAction()
		}
		return
	}
	switch key {
	case '\x1b', 'a':
		d.actions = nil
		d.refresh = true
	case 'k', 'j':
		const keys = actionKeys
		direction := 1
		if key == 'k' {
			direction = -1
		}
		index := strings.IndexRune(keys, a.selected)
		for range keys {
			index = (index + direction + len(keys)) % len(keys)
			if a.available(rune(keys[index])) {
				a.selected = rune(keys[index])
				break
			}
		}
	case '\r', 's', 'x', 'r', 'c':
		if key == '\r' {
			key = a.selected
		}
		if !a.available(key) {
			a.problem = "Unavailable in this workspace state."
			return
		}
		a.selected = key
		a.confirm = true
	}
}

type actionResult struct {
	action string
	err    error
}

func (d *dashboardSession) startAction() {
	change := workspace.Transition{
		File: d.w.File, Namespace: d.w.Namespace, State: d.actions.state,
		Action: d.actions.action(d.actions.selected),
	}
	out := make(chan actionResult, 1)
	d.actionDone = out
	d.actions = nil
	d.busy = map[string]string{
		workspace.Start: "Starting workspace…", workspace.Stop: "Stopping workspace…",
		workspace.Restart: "Restarting workspace…", workspace.Watch: "Enabling config watch…", workspace.Unwatch: "Disabling config watch…",
	}[change.Action]
	d.message = ""
	client := d.client
	go func() { out <- actionResult{change.Action, client.Transition(change)} }()
}

func (d *dashboardSession) finishAction(result actionResult) {
	d.actionDone = nil
	d.busy = ""
	d.cancelRefresh()
	d.refresh = true
	if result.err != nil {
		d.actionError = result.err.Error()
		return
	}
	d.message = map[string]string{
		workspace.Start: "Workspace started.", workspace.Stop: "Workspace stopped.",
		workspace.Restart: "Workspace restarted.", workspace.Watch: "Config watch enabled.", workspace.Unwatch: "Config watch disabled.",
	}[result.action]
}
