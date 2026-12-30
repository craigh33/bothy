package tui

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func screenText(t *testing.T, d *dashboard, width, height int, want ...string) string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(width, height)

	d.draw(screen)
	cells, _, _ := screen.GetContents()
	_, noColor := os.LookupEnv("NO_COLOR")
	var text strings.Builder
	for i, cell := range cells {
		if i > 0 && i%width == 0 {
			text.WriteByte('\n')
		}
		fg, bg, attrs := cell.Style.Decompose()
		if noColor && (fg != tcell.ColorDefault || bg != tcell.ColorDefault) {
			t.Fatal("screen used color with NO_COLOR set")
		}
		if string(cell.Runes) == "›" && attrs&tcell.AttrReverse == 0 {
			t.Fatal("selection is missing its highlight")
		}
		for _, r := range cell.Runes {
			if !unicode.IsPrint(r) {
				t.Fatalf("unprintable character %U reached the screen", r)
			}
			text.WriteRune(r)
		}
	}
	for _, part := range want {
		if !strings.Contains(text.String(), part) {
			t.Errorf("missing %q at %dx%d\n%s", part, width, height, text.String())
		}
	}
	return text.String()
}

func TestWorkspaceLayout(t *testing.T) {
	d := switchDashboard(t)
	d.rows[0].Ports = []string{"127.0.0.1:8080"}
	d.rows[0].Source = "compose"
	d.rows[0].Restarts = 3
	d.rows = append(d.rows, status.Service{Name: "db", Status: "Completed"})
	d.selections = []workspace.ServiceSelection{{Name: "web", Enabled: false}}
	d.lines = []string{"GET /orders"}
	d.view = logs
	for _, size := range [][2]int{{44, 12}, {74, 17}, {75, 20}, {80, 24}, {120, 30}, {144, 40}} {
		w, h := size[0], size[1]
		d.console = false
		screenText(
			t,
			&d.dashboard,
			w,
			h,
			"F1 Workspace",
			"F2 Library",
			"F3 Console",
			"shop@preview",
			"SERVICE",
			"› web",
			"Ready",
			"GET /orders",
		)
		d.console = true
		text := screenText(t, &d.dashboard, w, h, "web / Logs", "GET /orders")
		if strings.Contains(text, "SERVICE") {
			t.Fatalf("console still has full table at %d×%d", w, h)
		}
	}
	screenText(t, &d.dashboard, 120, 30, "Services · 2", "compose · :8080", "Completed")
	d.console = false
	screenText(t, &d.dashboard, 120, 30, "█▀▀▄", "NEXT START", "Disabled", ":8080", "2/2 ready", "Restarts 3", "q Quit")
}

func TestOutputPaging(t *testing.T) {
	d := switchDashboard(t)
	d.serviceSummary = "Disabled (1)  worker"
	for i := range 30 {
		d.lines = append(d.lines, "entry-"+strconv.Itoa(i))
	}
	for _, size := range [][2]int{{44, 12}, {80, 17}, {120, 26}} {
		w, h := size[0], size[1]
		d.offset = 0
		screenText(t, &d.dashboard, w, h, "entry-0")
		next := d.page
		d.scroll(tcell.KeyPgDn)
		screenText(t, &d.dashboard, w, h, "entry-"+strconv.Itoa(next))
		if d.start != next || d.page < 1 {
			t.Fatalf("start %d, expected %d at %dx%d", d.start, next, w, h)
		}
	}
}

func TestLibrary(t *testing.T) {
	d := switchDashboard(t)
	d.picker = true
	empty := screenText(t, &d.dashboard, 44, 12, "No saved workspaces", "open or create")
	if strings.Contains(empty, "Enter Open") {
		t.Error("empty list advertised open")
	}
	d.choices = []workspace.State{d.state}
	d.choices[0].Name = strings.Repeat("long", 20)
	d.incomplete = true
	screenText(
		t,
		&d.dashboard,
		44,
		12,
		"› long",
		"@preview",
		"watching",
		"bothy.yaml",
		"Unreadable files",
		"Enter Open",
	)
	d.choices[0].Cluster = "bothy-local"
	screenText(t, &d.dashboard, 75, 15, "bothy-local")
	screenText(t, &d.dashboard, 100, 23, "kind", "bothy-local", "CLUSTER", "@preview")
	d.help = true
	screenText(t, &d.dashboard, 44, 12, "F3 Console", "L Follow logs", "r Restart", "u Default", "Esc Back")
}

func TestEditorLayout(t *testing.T) {
	d := switchDashboard(t)
	d.openServices()
	d.editServices(' ')
	screenText(
		t,
		&d.dashboard,
		96,
		18,
		"Paused",
		"Config watch",
		"LAST SEEN",
		"Enabled → Disabled",
		"1 unsaved",
		"Esc discard",
	)
}
