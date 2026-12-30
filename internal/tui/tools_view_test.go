package tui

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
)

func toolsScreen(t *testing.T, panel *toolsPanel, width, height int, want ...string) string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(width, height)
	d := dashboard{tools: panel}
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
			t.Fatal("tool panel used color with NO_COLOR set")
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

func TestDrawToolPalette(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	p := toolsPanel{
		target: "shop@preview  ·  /" + strings.Repeat("界", 32) + "  ·  kind-bothy-dev",
		query:  strings.Repeat("q", 50) + "save",
		items:  make([]app.Tool, 26),
		index:  25,
	}
	for i := range p.items {
		p.items[i] = app.Tool{Title: fmt.Sprintf("Command %02d", i), Group: "Project"}
	}
	p.items[p.index] = app.Tool{
		Title:       "Save snapshot",
		Group:       "Database",
		Description: "Save a named snapshot or an archive.",
	}
	for _, size := range [][2]int{{44, 12}, {75, 16}, {120, 30}} {
		text := toolsScreen(
			t,
			&p,
			size[0],
			size[1],
			"Command palette",
			"26/26",
			"shop@preview",
			"kind-bothy-dev",
			"Search",
			"save▏",
			"› Save snapshot",
			"Database",
			p.items[p.index].Description,
			"Enter open",
			"Esc back",
		)
		if strings.Contains(text, "Command 00") {
			t.Error("command list did not scroll")
		}
		if size[0] >= wideScreen && !strings.Contains(text, "DESCRIPTION") {
			t.Error("missing command descriptions on a wide screen")
		}
	}
	p.items = nil
	p.query = "q"
	toolsScreen(t, &p, 44, 12, "Search  q▏", "No matching commands.", "Backspace", "Esc back")
}

func TestDrawToolForm(t *testing.T) {
	tool := app.Tool{Title: "Launch options", Confirm: "Launch?", Fields: make([]app.Field, 9)}
	tool.Fields[0] = app.Field{Key: "runtime", Label: "Runtime", Choices: []string{"kind", "orbstack"}}
	tool.Fields[8] = app.Field{Key: "config", Label: "Kubeconfig", Required: true, Hint: "Use a trusted file."}
	p := toolsPanel{
		target: "shop@qa", form: &tool, field: 8,
		values: map[string]string{"config": strings.Repeat("界", 64) + "/kube.yaml", "runtime": "kind"},
	}
	text := toolsScreen(t, &p, 44, 12, "Launch options", "shop@qa", "9/9", "› Kubeconfig *", "…", "/kube.yaml▏",
		"* Required", "Use a trusted file.", "Enter review", "Esc back")
	if strings.Contains(text, "Runtime") {
		t.Error("form did not scroll to the selected field")
	}
	p.field = 0
	toolsScreen(t, &p, 44, 12, "› Runtime", "‹ kind ›", "←→", "Enter review", "Esc back")
	p.problem = "Invalid context.\x1b[2J Choose a different cluster."
	toolsScreen(t, &p, 120, 30, "Invalid context.", "Choose a different cluster.", "Shift-Tab", "Backspace", "Ctrl-U")
}

func TestDrawToolConfirmation(t *testing.T) {
	d := switchDashboard(t)
	d.openTools()
	p := toolsPanel{
		workspace: d.tools.workspace,
		target:    "shop@preview", confirm: true,
		form: &app.Tool{
			ID: app.Restore, Title: "Restore snapshot", Confirm: "Replace objects? This can delete data.",
			Fields: []app.Field{
				{Key: app.Service, Label: "Service"},
				{Key: "database", Label: "Database"},
				{Key: "name", Label: "Snapshot name"},
				{Key: "input", Label: "Input archive"},
			},
		},
		values: map[string]string{app.Service: "postgis", "name": "nightly"},
	}
	var err error
	p.plan, err = app.Prepare(p.workspace, app.Restore, p.values)
	if err != nil {
		t.Fatal(err)
	}
	toolsScreen(t, &p, 44, 12, "Confirm", "Restore snapshot", "shop@preview", "This can delete data.",
		"Service  postgis", "Database  app", "Snapshot name  nightly", "y confirm", "Esc edit")
	p.values["database"] = "shop"
	p.values["name"] = ""
	p.values["input"] = "/backup/" + strings.Repeat("daily/", 90) + "restore.dump"
	p.plan, err = app.Prepare(p.workspace, app.Restore, p.values)
	if err != nil {
		t.Fatal(err)
	}
	p.scroll = math.MaxInt
	toolsScreen(t, &p, 44, 12, "This can delete data.", "restore.dump", "Lines", "y confirm", "Esc edit")
	if p.scroll <= 0 || p.scroll == math.MaxInt {
		t.Fatalf("confirmation scroll = %d", p.scroll)
	}
	p.scroll = 0
	toolsScreen(t, &p, 120, 30, "Database  shop", "Input archive  /backup/", "restore.dump")
}

func TestDrawToolPage(t *testing.T) {
	p := toolsPanel{
		form:   &app.Tool{Title: "Read logs"},
		target: "shop",
		scroll: -1,
		result: []string{
			"first\x1b[2Jline",
			strings.Repeat("界", 60) + " tail",
			"four",
			"five",
			"six",
			"seven",
			"eight",
			"last",
		},
	}
	toolsScreen(t, &p, 44, 12, "Success", "first [2Jline", "tail", "Lines", "PgUp/Dn", "Esc back")
	if p.scroll != 0 {
		t.Fatalf("negative scroll = %d", p.scroll)
	}
	p.scroll = math.MaxInt
	text := toolsScreen(t, &p, 44, 12, "last", "Lines")
	if strings.Contains(text, "first") || p.scroll != 3 {
		t.Fatalf("wrapped lines did not scroll to the end, offset %d\n%s", p.scroll, text)
	}
	p.resultErr = sharing.ErrDenied
	toolsScreen(t, &p, 120, 30, "Failed", "first", "last")
	if p.scroll != 0 {
		t.Fatalf("stale offset after resizing: %d", p.scroll)
	}
	p.resultErr = sharing.ErrPending
	toolsScreen(t, &p, 120, 30, "Pending")
	p.resultErr = sharing.ErrUnknown
	toolsScreen(t, &p, 120, 30, "Unknown")
}

func TestDrawToolProgress(t *testing.T) {
	p := toolsPanel{form: &app.Tool{Title: "Compare runtimes"}, target: "shop"}
	toolsScreen(t, &p, 44, 12, "Enter run", "Esc back")
	p.running = true
	toolsScreen(t, &p, 44, 12, "Running…", "Ctrl-C quit")
	p.form = &app.Tool{ID: app.Proxy, Title: "Run HTTP proxy"}
	p.result = []string{"http://127.0.0.1:8888"}
	toolsScreen(t, &p, 44, 12, "Proxy running", "127.0.0.1:8888", "Esc stop")
	p.running = false
	p.result = []string{}
	toolsScreen(t, &p, 44, 12, "Success", "No output.", "Esc back")
}
