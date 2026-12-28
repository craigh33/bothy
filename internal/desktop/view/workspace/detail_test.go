//go:build desktop

package workspace

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/craigh33/bothy/internal/app"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/status"
)

func TestMetricsLayout(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	history := map[string][]status.Usage{"api": {{CPU: 23, Memory: 65536}}}
	d := dashboard{model: &viewmodel.Workspace{Selected: "api", History: history}}
	d.model.Snapshot.Rows = []status.Service{{Name: "api", Usage: &history["api"][0]}}
	w := test.NewWindow(d.detailContent())
	defer w.Close()
	w.Resize(fyne.NewSize(800, 300))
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
	d := dashboard{model: &viewmodel.Workspace{Selected: "api"}}
	w := test.NewWindow(d.detailContent())
	defer w.Close()
	d.model.Current.Owner = "preview"
	d.updateDetails()
	d.details.filter.SetText("checkout")
	d.updateDetails()
	if d.details.filter.Text != "checkout" {
		t.Fatal("refresh lost the current filter")
	}
	d.model.Current.Owner = "local"
	d.updateDetails()
	if d.details.filter.Text != "" {
		t.Fatal("workspace inherited the previous filter")
	}
}
