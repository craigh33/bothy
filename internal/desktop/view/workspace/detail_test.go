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
	history := map[string][]status.Usage{"api": {{CPU: 23, Memory: 65536}}}
	d := dashboard{model: &viewmodel.Workspace{Selected: "api", History: history}}
	d.model.View = app.Logs
	d.model.Snapshot.Rows = []status.Service{{Name: "api", Usage: &history["api"][0]}}
	w := test.NewWindow(d.detailContent())
	defer w.Close()
	w.Resize(fyne.NewSize(800, 480))
	w.Show()
	d.updateDetails()
	p := &d.details
	original := gui.Driver().AbsolutePositionForObject(p.list).Y
	d.model.View = app.Metrics
	d.updateDetails()
	bottom := gui.Driver().AbsolutePositionForObject(p.graphs).Y + p.graphs.Size().Height
	top := gui.Driver().AbsolutePositionForObject(p.list).Y
	if !p.graphs.Visible() || top <= original || top < bottom {
		t.Fatalf("list %v, plot bottom %v, original %v", top, bottom, original)
	}
	d.model.Page = viewmodel.ConsolePage
	d.model.View = app.Logs
	w.Resize(fyne.NewSize(1100, 500))
	d.updateDetails()
	start := gui.Driver().AbsolutePositionForObject(p.graphs).X
	right := gui.Driver().AbsolutePositionForObject(p.list).X + p.list.Size().Width
	if !p.graphs.Visible() || start < right {
		t.Fatalf("console chart starts at %v, output ends at %v", start, right)
	}
	d.model.Page = viewmodel.WorkspacePage
	d.model.View = app.Metrics
	w.Resize(fyne.NewSize(800, 480))
	d.model.Snapshot.Rows[0].Usage = nil
	d.updateDetails()
	if p.graphs.Visible() {
		t.Fatal("chart still visible without a current sample")
	}
	d.model.View = app.Logs
	d.updateDetails()
	if p.graphs.Visible() || gui.Driver().AbsolutePositionForObject(p.list).Y != original {
		t.Fatal("graph space left on logs tab")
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
	p.list.ScrollToOffset(640)
	d.updateDetails()
	if got := p.list.GetScrollOffset(); got != 640 {
		t.Fatalf("refresh moved the reader to %v", got)
	}
	m.Selected, m.Snapshot.Logs = "web", nil
	d.updateDetails()
	m.Selected = "api"
	d.updateDetails()
	m.Snapshot.Logs = logs
	d.updateDetails()
	if got := p.list.GetScrollOffset(); got != 640 || p.filter.Text != "checkout" {
		t.Errorf("restored offset %v, filter %q", got, p.filter.Text)
	}
	p.list.ScrollToBottom()
	previous := p.list.GetScrollOffset()
	m.Snapshot.Logs = append(m.Snapshot.Logs, "checkout complete")
	d.updateDetails()
	offset := p.list.GetScrollOffset()
	p.list.ScrollToBottom()
	if got := p.list.GetScrollOffset(); offset <= previous || offset != got {
		t.Errorf("following at %v after append, want %v", offset, got)
	}
	p.list.ScrollToOffset(320)
	m.Snapshot.Logs = append(m.Snapshot.Logs, "checkout")
	d.updateDetails()
	if got := p.list.GetScrollOffset(); got != 320 {
		t.Fatalf("appending while reading moved the reader to %v", got)
	}
}
