package tui

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/store"
	"github.com/craigh33/bothy/internal/workspace"
)

func switchDashboard(t *testing.T) dashboardSession {
	t.Helper()
	w := workspace.Workspace{Home: t.TempDir(), File: filepath.Join(t.TempDir(), "bothy.yaml")}
	const config = "name: shop\nprofiles: {quick: [web]}\nprojects: {api: {}, web: {}, worker: {deploy: false}}\n"
	if err := os.WriteFile(w.File, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Open("preview", "", false); err != nil {
		t.Fatal(err)
	}
	w.State = workspace.State{
		Name: "shop", Environment: "preview", Namespace: w.Namespace, Path: w.File,
		Cluster: "local", Runtime: "kind", Phase: watchingPhase, Profile: "quick", WatchConfig: true,
	}
	if err := store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	d := dashboardSession{w: w}
	d.snapshot = snapshot{
		state:   w.State,
		rows:    []status.Service{{Name: "web", Status: readyStatus}},
		updated: time.Now(),
	}
	return d
}

func TestEditServices(t *testing.T) {
	d := switchDashboard(t)
	if got := disabledSummary(&d.w); got != "Disabled (2)   api, worker" {
		t.Fatal(got)
	}
	for _, event := range []tcell.Event{
		tcell.NewEventKey(tcell.KeyRune, 't', tcell.ModNone),
		tcell.NewEventKey(tcell.KeyRune, ' ', tcell.ModNone),
		tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone),
		tcell.NewEventPaste(true),
		tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone),
		tcell.NewEventPaste(false),
		tcell.NewEventKey(tcell.KeyRune, ' ', tcell.ModNone),
	} {
		if err := d.handleEvent(t.Context(), event); err != nil {
			t.Fatal(err)
		}
	}
	e := d.editor
	if e == nil || !e.watching || !e.rows[0].Enabled || e.rows[1].Enabled || e.original[0].Enabled || d.paused {
		t.Fatalf("staged selection: %+v", e)
	}
	if got, err := d.w.ServiceOverrides(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	d.editServices('\r')
	if d.editor != nil || !d.refresh || !strings.Contains(d.message, "watcher") {
		t.Fatal(d.editor, d.refresh, d.message)
	}
	if got, err := d.w.ServiceOverrides(); err != nil || !maps.Equal(got, map[string]bool{"api": true, "web": false}) {
		t.Fatal(got, err)
	}
	d.openServices()
	d.editServices('u')
	d.editServices('k')
	d.editServices('u')
	d.editServices('\r')
	if got, err := d.w.ServiceOverrides(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestSaveServices(t *testing.T) {
	d := switchDashboard(t)
	d.openServices()
	d.editServices(' ')
	d.editServices('\r')
	if d.editor == nil || !strings.Contains(d.editor.problem, "at least one") {
		t.Fatal(d.editor)
	}
	d.editServices('k')
	d.editServices(' ')
	if err := d.w.SetServices([]string{"api"}, "disable"); err != nil {
		t.Fatal(err)
	}
	d.editServices('\r')
	if d.editor == nil || !strings.Contains(d.editor.problem, "api changed") {
		t.Fatal(d.editor)
	}
	d.editServices('\x1b')
	if got, err := d.w.ServiceOverrides(); err != nil || !maps.Equal(got, map[string]bool{"api": false}) ||
		d.editor != nil {
		t.Fatal(got, err)
	}
}

func TestOpenServices(t *testing.T) {
	d := switchDashboard(t)
	d.w.State.DevServices = []string{"api"}
	if err := store.Save(d.w.StatePath, d.w.State); err != nil {
		t.Fatal(err)
	}
	d.openServices()
	d.editServices('k')
	d.editServices(' ')
	if d.editor.problem == "" || !d.editor.rows[0].Enabled {
		t.Fatal(d.editor)
	}
	d.editServices('j')
	d.editServices(' ')
	d.w.State.Phase = "stopped"
	if err := store.Save(d.w.StatePath, d.w.State); err != nil {
		t.Fatal(err)
	}
	d.editServices('\r')
	if d.editor == nil || !strings.Contains(d.editor.problem, "Launch changed") {
		t.Fatal(d.editor)
	}
	if got, err := d.w.ServiceOverrides(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestPickServiceWorkspace(t *testing.T) {
	d := switchDashboard(t)
	preview := d.w
	if _, err := d.w.Open("other", "", false); err != nil {
		t.Fatal(err)
	}
	d.w.State.Name = preview.State.Name
	d.snapshot = snapshot{state: d.w.State}
	d.openServices()
	d.editServices(' ')
	d.editServices('\r')
	if d.editor != nil || !strings.Contains(d.message, "next up") {
		t.Fatal(d.editor, d.message)
	}
	s := inspect(t.Context(), d.w, "", overview)
	if s.err != nil || s.state.String() != "shop@other" || s.serviceSummary != "Disabled (2)   api, worker" {
		t.Fatal(s)
	}
	d.choices = []workspace.State{preview.State}
	d.pick('\r')
	d.openServices()
	d.editServices('j')
	d.editServices('j')
	d.editServices(' ')
	d.editServices('\r')
	if got, err := preview.ServiceOverrides(); err != nil || !maps.Equal(got, map[string]bool{"worker": true}) {
		t.Fatal(got, err)
	}
}

func TestDrawEditor(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	d := switchDashboard(t)
	d.openServices()
	d.editServices(' ')
	for _, width := range []int{44, 92} {
		screen.SetSize(width, 12)
		d.draw(screen)
		cells, _, _ := screen.GetContents()
		var visible strings.Builder
		for _, cell := range cells {
			visible.WriteString(string(cell.Runes))
		}
		text := visible.String()
		for _, want := range []string{"api", "Disabled", "›*  web", "worker", "1 unsaved", "Enter save", "Esc"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q at %d: %s", want, width, text)
			}
		}
		if width >= wideScreen && (!strings.Contains(text, readyStatus) || !strings.Contains(text, "Not deployed")) {
			t.Fatal(text)
		}
	}
}
