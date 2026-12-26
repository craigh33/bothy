package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/workspace"
)

func actionScreen(t *testing.T, panel *actionPanel, width, height int) string {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(width, height)
	d := dashboard{actions: panel}
	d.draw(screen)
	cells, _, _ := screen.GetContents()
	var visible strings.Builder
	for i, cell := range cells {
		if i != 0 && i%width == 0 {
			visible.WriteByte('\n')
		}
		visible.WriteString(string(cell.Runes))
		if string(cell.Runes) == "›" {
			if _, _, attrs := cell.Style.Decompose(); attrs&tcell.AttrReverse == 0 {
				t.Error("selection needs a visible highlight")
			}
		}
	}
	return visible.String()
}

func TestDrawActions(t *testing.T) {
	panel := actionPanel{
		state: workspace.State{
			Name: "shop", Environment: "preview", Phase: runningPhase, Namespace: "bothy-test",
			Runtime: "kubeconfig", Cluster: "team-dev",
		},
		selected: 'r',
	}
	for _, size := range [][2]int{{44, 12}, {75, 16}, {100, 26}} {
		screen := actionScreen(t, &panel, size[0], size[1])
		for _, want := range []string{
			"Workspace actions", "RUNNING", "shop@preview", "kubeconfig", "team-dev", "Unavailable",
			"s Start", "x Stop", "› r Restart", "c Enable config watch", "after you close the UI.",
			"↑↓", "j/k", "Enter select", "y confirm", "Esc back",
		} {
			if !strings.Contains(screen, want) {
				t.Errorf("missing %q at %v\n%s", want, size, screen)
			}
		}
	}
}

func TestDrawActionConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name, phase string
		key         rune
		watch       bool
		want        []string
	}{
		{"start", "", 's', false, []string{"Start workspace?", "NOT STARTED", "Automatic runtime"}},
		{"stop", runningPhase, 'x', false, []string{"Stop workspace?", "Helm", "data may be lost."}},
		{"restart", watchingPhase, 'r', true, []string{"Restart workspace?", "resume config watch", "Helm", "data may be lost."}},
		{"enable", runningPhase, 'c', false, []string{"Enable config watch?", "trusted config", "run build commands", "close the UI."}},
		{"switch", watchingPhase, 'c', false, []string{"Enable config watch?", "Helm uninstall", "trusted config", "build commands"}},
		{"disable", watchingPhase, 'c', true, []string{"Disable config watch?", "bothy up", "Helm", "data may be lost."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := workspace.State{Name: "shop", Environment: "qa", Phase: tc.phase, WatchConfig: tc.watch}
			if tc.phase != "" {
				state.Runtime, state.Cluster = "kind", "bothy-local"
				tc.want = append(tc.want, "kind", "bothy-local")
			}
			panel := actionPanel{state: state, selected: tc.key, confirm: true}
			screen := actionScreen(t, &panel, 44, 12)
			for _, want := range append(tc.want, "shop@qa", "y confirm", "Esc back") {
				if !strings.Contains(screen, want) {
					t.Errorf("missing %q\n%s", want, screen)
				}
			}
		})
	}
}

func TestDrawActionTarget(t *testing.T) {
	panel := actionPanel{
		state: workspace.State{
			Name: strings.Repeat("a", 55), Environment: "preview",
			Runtime: "kubeconfig", Cluster: strings.Repeat("界", 25) + "/team-east",
		},
		problem: "Workspace changed.\x1b[2J Check the target before retrying.",
	}
	screen := actionScreen(t, &panel, 44, 12)
	for _, want := range []string{"…", "@preview", "kubeconfig", "/team-east", "Workspace changed. [2J", "retrying.", "Esc back"} {
		if !strings.Contains(screen, want) {
			t.Errorf("missing %q\n%s", want, screen)
		}
	}
}
