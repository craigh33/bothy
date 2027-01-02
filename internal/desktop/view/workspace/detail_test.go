//go:build desktop

package workspace

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/view/settings"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestExternalDetails(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	d := dashboard{model: &viewmodel.Workspace{Selected: "payments"}}
	d.model.Snapshot.External = []workspace.ServiceSelection{{Name: "payments", Owner: "linked"}}
	w := test.NewWindow(d.detailContent())
	defer w.Close()
	d.updateDetails()
	p := &d.details
	if p.actions.Visible() || p.tabs[app.Logs].Visible() || p.tabs[app.Events].Visible() ||
		!p.tabs[app.Overview].Visible() {
		t.Fatal("external service should only offer its overview")
	}
	d.model.Selected = "api"
	d.updateDetails()
	if !p.actions.Visible() || !p.tabs[app.Logs].Visible() || !p.tabs[app.Events].Visible() {
		t.Fatal("returning to a managed service did not restore controls")
	}
}

func TestMetricsLayout(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	w := gui.NewWindow("Bothy")
	defer w.Close()
	d := newDashboard(t.Context(), w, app.Client{Home: t.TempDir()}, "dev")
	defer d.model.Close()
	w.Show()
	w.Resize(fyne.NewSize(1280, 800))
	history := map[string][]status.Usage{"api": {{CPU: 23, Memory: 65536}}}
	m := d.model
	m.Current.File, m.Selected, m.History, m.View = "bothy.yaml", "api", history, app.Logs
	m.Snapshot.Rows = []status.Service{{Name: "api", Usage: &history["api"][0]}}
	d.render()
	pos := gui.Driver().AbsolutePositionForObject
	p := &d.details
	if !p.graphs.Visible() || pos(p.graphs).X < pos(p.output.List).X+p.output.List.Size().Width ||
		pos(p.output.List).Y < pos(d.table).Y+d.table.Size().Height {
		t.Fatal("expected full-width table above output with plots to its right")
	}
	original := p.output.List.Size().Width
	m.Page = viewmodel.ConsolePage
	d.render()
	if !p.graphs.Visible() || pos(p.graphs).X+p.graphs.Size().Width > pos(p.output.List).X ||
		pos(p.graphs).Y < pos(d.console).Y+d.console.Size().Height {
		t.Fatal("console must put metrics below the service list")
	}
	m.Page = viewmodel.WorkspacePage
	m.Snapshot.Rows[0].Usage = nil
	d.render()
	if p.graphs.Visible() || p.output.List.Size().Width <= original {
		t.Fatal("missing measurements must release plot space")
	}
	m.Snapshot.Rows[0].Usage = &history["api"][0]
	m.ToggleMetrics()
	if p.graphs.Visible() || p.output.List.Size().Width <= original {
		t.Fatal("hidden charts reserved output space")
	}
}

func TestWorkspaceFilter(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	d := dashboard{model: &viewmodel.Workspace{Selected: "api", View: app.Logs}}
	w := test.NewWindow(d.detailContent())
	defer w.Close()
	d.model.Current.Owner = "preview"
	d.updateDetails()
	d.details.filter.SetText("checkout")
	d.updateDetails()
	if d.details.filter.Text != "checkout" {
		t.Fatal("refresh lost the current filter")
	}
	d.model.View = app.Events
	d.updateDetails()
	if d.details.filter.Text != "" {
		t.Fatal("events inherited the logs filter")
	}
	d.details.filter.SetText("scheduled")
	d.model.View = app.Logs
	d.updateDetails()
	if d.details.filter.Text != "checkout" {
		t.Fatal("log filter lost on return")
	}
	d.model.Selected = "web"
	d.updateDetails()
	if d.details.filter.Text != "" {
		t.Fatal("filter leaked across services")
	}
	d.model.Selected = "api"
	d.model.Current.Owner = "local"
	d.updateDetails()
	if d.details.filter.Text != "" {
		t.Fatal("workspace inherited the previous filter")
	}
}

func TestDetailScroll(t *testing.T) {
	gui := test.NewTempApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	m := &viewmodel.Workspace{Selected: "api", View: app.Logs}
	d := dashboard{model: m}
	w := test.NewTempWindow(t, d.detailContent())
	w.Resize(fyne.NewSize(800, 480))
	logs := make([]string, 100)
	for i := range logs {
		logs[i] = "checkout"
	}
	m.Snapshot.Logs = logs
	d.updateDetails()
	p := &d.details
	p.filter.SetText("checkout")
	p.output.List.ScrollToOffset(640)
	d.updateDetails()
	if got := p.output.List.GetScrollOffset(); got != 640 {
		t.Fatalf("refresh moved the reader to %v", got)
	}
	m.Selected, m.Snapshot.Logs = "web", nil
	d.updateDetails()
	m.Selected = "api"
	d.updateDetails()
	m.Snapshot.Logs = logs
	d.updateDetails()
	if got := p.output.List.GetScrollOffset(); got != 640 || p.filter.Text != "checkout" {
		t.Errorf("restored offset %v, filter %q", got, p.filter.Text)
	}
	p.output.List.ScrollToBottom()
	previous := p.output.List.GetScrollOffset()
	m.Snapshot.Logs = append(m.Snapshot.Logs, "checkout complete")
	d.updateDetails()
	offset := p.output.List.GetScrollOffset()
	p.output.List.ScrollToBottom()
	if got := p.output.List.GetScrollOffset(); offset <= previous || offset != got {
		t.Errorf("following at %v after append, want %v", offset, got)
	}
	p.output.List.ScrollToOffset(320)
	m.Snapshot.Logs = append(m.Snapshot.Logs, "checkout")
	d.updateDetails()
	if got := p.output.List.GetScrollOffset(); got != 320 {
		t.Fatalf("appending while reading moved the reader to %v", got)
	}
}

func TestMetricsKeepColumns(t *testing.T) {
	d := scaledDashboard(t, 100)
	d.model.View = app.Metrics
	d.model.Snapshot.Rows = []status.Service{{Name: "api", Usage: &status.Usage{CPU: 22}}}
	d.render()
	p := &d.details
	p.output.Content.Resize(fyne.NewSize(114, 180))
	if p.wrap.Visible() || len(p.output.Lines) != 1 || p.output.Raw[0] != p.output.Lines[0] {
		t.Fatalf("metrics affected by hidden wrap setting: %q", p.output.Lines)
	}
}
