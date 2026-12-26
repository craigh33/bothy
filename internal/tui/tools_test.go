package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/app"
)

func TestHandleTools(t *testing.T) {
	d := switchDashboard(t)
	key := func(k tcell.Key, r rune) {
		t.Helper()
		if err := d.handleEvent(t.Context(), tcell.NewEventKey(k, r, tcell.ModNone)); err != nil {
			t.Fatal(err)
		}
	}
	key(tcell.KeyCtrlP, 0)
	for _, r := range "db restore" {
		key(tcell.KeyRune, r)
	}
	key(tcell.KeyEnter, 0)
	p := d.tools
	if p.form == nil || p.form.ID != app.Restore || p.workspace.State.String() != "shop@preview" {
		t.Fatal(p)
	}
	key(tcell.KeyEnter, 0)
	if p.problem == "" || p.confirm {
		t.Fatal("restore accepted an empty input")
	}
	key(tcell.KeyRight, 0)
	key(tcell.KeyTab, 0)
	for _, r := range "quiet" {
		key(tcell.KeyRune, r)
	}
	key(tcell.KeyTab, 0)
	key(tcell.KeyRune, 'a')
	key(tcell.KeyEnter, 0)
	if d.quit || p.values[app.Service] != "postgis" || p.values["database"] != "quiet" || !p.confirm {
		t.Fatal(p)
	}
	for _, event := range []tcell.Event{tcell.NewEventPaste(true), tcell.NewEventKey(tcell.KeyRune, 'y', tcell.ModNone), tcell.NewEventPaste(false)} {
		if err := d.handleEvent(t.Context(), event); err != nil {
			t.Fatal(err)
		}
	}
	if p.running || d.toolDone != nil {
		t.Fatal("paste confirmed a restore")
	}
	for range 3 {
		key(tcell.KeyEscape, 0)
	}
	if d.tools != nil || !d.refresh {
		t.Fatal(d.tools)
	}
}

func TestOpenTools(t *testing.T) {
	d := switchDashboard(t)
	d.openServices()
	d.editServices(' ')
	d.openTools()
	if d.tools != nil || d.editor == nil || !strings.Contains(d.editor.problem, "Save") {
		t.Fatal("lost unsaved changes")
	}
	d.editServices(' ')
	d.openTools()
	if d.editor != nil || d.tools == nil || len(d.tools.items) == 0 {
		t.Fatal("could not open command palette")
	}
	d.picker = true
	d.openTools()
	for _, tool := range d.tools.items {
		if tool.ID == app.Restore || tool.ID == app.Up {
			t.Fatal("stale workspace action in picker")
		}
	}
}

func TestToolSearch(t *testing.T) {
	d := switchDashboard(t)
	for _, command := range []string{"db snapshot", "db snapshots", "db connect", "ports --repair", "services --reset"} {
		d.openTools()
		for _, r := range command {
			d.tools.search(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
		}
		want := strings.TrimPrefix(strings.Fields(command)[1], "--")
		if len(d.tools.items) == 0 || d.tools.items[0].ID != want {
			t.Errorf("command %q failed", command)
		}
	}
}
