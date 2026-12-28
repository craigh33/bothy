//go:build desktop

package view

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/viewmodel"
	"github.com/craigh33/bothy/internal/status"
)

func TestMetricsLayout(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	history := map[string][]status.Usage{"api": {{CPU: 23, Memory: 65536}}}
	d := dashboard{model: &viewmodel.Workspace{Selected: "api", History: history}}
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
	d.model.View = app.Logs
	d.updateDetails()
	if p.graphs.Visible() || gui.Driver().AbsolutePositionForObject(p.list).Y != original {
		t.Fatal("graph space left on logs tab")
	}
}
