package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestDraw(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	sample := status.Usage{CPU: 25, Memory: 4 << 20}
	d := dashboard{
		snapshot: snapshot{
			state:   workspace.State{Name: "shop", Phase: "running"},
			rows:    []status.Service{{Name: "api", Status: "Ready", Ready: 1, Desired: 1, Usage: &sample}},
			lines:   []string{"unrelated", "POST /Welcome\x1b[2J"},
			updated: time.Now(),
		},
		history: map[string][]status.Usage{"api": {sample}},
		filter:  "welcome",
	}
	for _, tc := range []struct {
		view  pane
		width int
		want  string
	}{
		{logs, 92, "POST /Welcome [2J"},
		{metrics, 56, "25.0 mCPU    4.0 MiB"},
		{metrics, 92, "RAM  █"},
		{overview, 35, "resize to"},
	} {
		screen.SetSize(tc.width, 20)
		d.view = tc.view
		d.draw(screen)
		cells, _, _ := screen.GetContents()
		var visible strings.Builder
		for _, cell := range cells {
			visible.WriteString(string(cell.Runes))
		}
		text := visible.String()
		if !strings.Contains(text, tc.want) || strings.Contains(text, "unrelated") ||
			strings.ContainsRune(text, '\x1b') {
			t.Fatalf("%s at %d: %q", tc.view, tc.width, text)
		}
		d.filter = ""
	}
}

func TestHandleEvent(t *testing.T) {
	ctx := context.Background()
	pendingCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	d := dashboardSession{pending: make(chan snapshot), cancel: cancel}
	d.rows = []status.Service{{Name: "api"}, {Name: "web"}}
	for _, event := range []tcell.Event{
		tcell.NewEventPaste(true),
		tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone),
		tcell.NewEventPaste(false),
		tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone),
		tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone),
	} {
		if err := d.handleEvent(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	if d.quit || d.confirm != "web" || d.pending != nil || pendingCtx.Err() == nil {
		t.Fatalf("quit=%t, confirm=%q, pending=%v, context=%v", d.quit, d.confirm, d.pending, pendingCtx.Err())
	}
	if err := d.handleEvent(ctx, tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone)); err != nil || d.confirm != "" {
		t.Fatal(d.confirm, err)
	}
}

func TestRestartChangedWorkspace(t *testing.T) {
	d := switchDashboard(t)
	d.client = app.Client{Home: d.w.Home, Binary: filepath.Join(d.w.Home, "missing")}
	if err := d.handleEvent(t.Context(), tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone)); err != nil {
		t.Fatal(err)
	}
	if d.confirm != "web" {
		t.Fatal("expected restart confirmation", d.confirm)
	}
	replacement := d.state
	replacement.Cluster = "another-cluster"
	if err := store.Save(d.w.StatePath, replacement); err != nil {
		t.Fatal(err)
	}
	if err := d.handleEvent(t.Context(), tcell.NewEventKey(tcell.KeyRune, 'y', tcell.ModNone)); err != nil {
		t.Fatal(err)
	}
	if d.toolDone == nil {
		t.Fatal("restart not submitted", d.actionError)
	}
	d.finishTool(<-d.toolDone)
	if !strings.Contains(d.actionError, "workspace changed") || !d.refresh {
		t.Fatalf("expected refresh after stale confirmation, got %q", d.actionError)
	}
}

func TestPick(t *testing.T) {
	saved := switchDashboard(t).w
	d := dashboardSession{w: workspace.Workspace{Home: saved.Home}}
	d.picker = true
	d.choices = []workspace.State{saved.State}
	d.rows = []status.Service{{Name: "other"}}
	d.pick('\r')
	want := filepath.Join(d.w.Home, "stacks", saved.Owner, "state.json")
	if d.w.StatePath != want || d.w.Namespace != d.state.Namespace || d.state.Name != "shop" {
		t.Fatal(d.w.StatePath, d.w.Namespace, d.state)
	}
	if d.picker || !d.refresh || len(d.rows) > 0 {
		t.Fatal("workspace switch kept old dashboard state")
	}
}

func TestNavigatePage(t *testing.T) {
	d := switchDashboard(t)
	d.view = logs
	d.filter = "request"
	d.paused = true
	press := func(key tcell.Key) {
		t.Helper()
		if err := d.handleEvent(t.Context(), tcell.NewEventKey(key, 0, tcell.ModNone)); err != nil {
			t.Fatal(err)
		}
	}
	press(tcell.KeyF3)
	if !d.console || d.refresh || d.picker || d.selected() != "web" || d.filter != "request" {
		t.Error("console lost selection or resumed refresh")
	}
	press(tcell.KeyF2)
	if !d.picker || !d.refresh {
		t.Error("library did not request workspaces")
	}
	press(tcell.KeyEscape)
	if d.picker || !d.console {
		t.Error("library did not return to console")
	}
	press(tcell.KeyF1)
	if d.console || d.picker || d.view != logs {
		t.Error("workspace did not keep Logs")
	}
	d.openServices()
	d.editServices(' ')
	press(tcell.KeyF2)
	if d.editor == nil || !d.editor.Changed() || d.editor.problem != saveFirst || d.picker {
		t.Error("navigation lost staged changes")
	}
}

func TestUndersizedInput(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	d := switchDashboard(t)
	d.screen = screen
	d.openServices()
	screen.SetSize(43, 12)
	press := func(key rune) {
		t.Helper()
		if err := d.handleEvent(t.Context(), tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone)); err != nil {
			t.Fatal(err)
		}
	}
	press(' ')
	press(':')
	if d.editor == nil || d.editor.Changed() || d.tools != nil {
		t.Error("hidden editor took input")
	}
	screen.SetSize(44, 12)
	press(' ')
	if !d.editor.Changed() {
		t.Error("editor did not resume after resize")
	}
	screen.SetSize(80, 11)
	d.editor = nil
	d.confirm = "other"
	press('y')
	if d.confirm == "" {
		t.Error("hidden restart confirmation took input")
	}
	d.pasting = true
	press('q')
	if d.quit {
		t.Error("paste quit while undersized")
	}
	d.pasting = false
	press('q')
	if !d.quit {
		t.Error("could not quit")
	}
}
