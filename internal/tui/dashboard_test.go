package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/status"
	"github.com/craigh33/bothy/internal/workspace"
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
		if !strings.Contains(text, tc.want) || strings.Contains(text, "unrelated") || strings.ContainsRune(text, '\x1b') {
			t.Fatalf("%s at %d: %q", panes[tc.view], tc.width, text)
		}
		d.filter = ""
	}
}
