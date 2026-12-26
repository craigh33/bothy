package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestChooseAction(t *testing.T) {
	d := switchDashboard(t)
	d.openActions()
	a := d.actions
	if a == nil || a.selected != 'x' || a.available('s') || !a.watching() {
		t.Fatal(a)
	}
	d.chooseAction('j')
	d.chooseAction('\r')
	if !a.confirm || a.selected != 'r' {
		t.Fatal(a)
	}
	for _, event := range []tcell.Event{
		tcell.NewEventPaste(true), tcell.NewEventKey(tcell.KeyRune, 'y', tcell.ModNone), tcell.NewEventPaste(false),
		tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone),
	} {
		if err := d.handleEvent(t.Context(), event); err != nil {
			t.Fatal(err)
		}
	}
	if d.busy != "" || d.actionDone != nil || d.actions == nil || a.confirm {
		t.Fatal("cancel or paste launched a process")
	}
	d.chooseAction('s')
	if a.problem == "" || a.confirm {
		t.Fatal(a)
	}
	d.chooseAction('c')
	if !a.confirm || a.action(a.selected) != workspace.Unwatch {
		t.Fatal(a)
	}
	d.chooseAction('n')
	d.chooseAction('\x1b')
	if d.actions != nil || !d.refresh {
		t.Fatal(d.actions, d.refresh)
	}
}

func TestOpenActions(t *testing.T) {
	d := switchDashboard(t)
	if _, err := d.w.Open("fresh", "", false); err != nil {
		t.Fatal(err)
	}
	d.openServices()
	d.editServices(' ')
	d.editServices('a')
	if d.actions != nil || d.editor == nil || d.editor.problem == "" {
		t.Fatal("discarded unsaved changes")
	}
	d.editServices(' ')
	d.editServices('a')
	a := d.actions
	if d.editor != nil || a == nil || a.state.Environment != "fresh" || a.selected != 's' {
		t.Fatal(d.editor, a)
	}
	d.chooseAction('k')
	if a.selected != 'c' || a.action(a.selected) != workspace.Watch || a.available('r') || a.available('x') {
		t.Fatal(a)
	}
}

func TestFinishAction(t *testing.T) {
	d := switchDashboard(t)
	d.busy = "Starting"
	d.actionDone = make(chan actionResult)
	if err := d.handleEvent(t.Context(), tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModNone)); err != nil || d.picker {
		t.Fatal(err)
	}
	d.finishAction(actionResult{workspace.Start, errors.New("missing file")})
	if d.busy != "" || d.actionDone != nil || d.actionError != "missing file" || !d.refresh {
		t.Fatal(d.actionError)
	}
	if err := d.handleEvent(t.Context(), tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)); err != nil {
		t.Fatal(err)
	}
	d.finishAction(actionResult{action: workspace.Restart})
	if !strings.Contains(d.message, "restarted") || d.actionError != "" {
		t.Fatal(d.message, d.actionError)
	}
}
