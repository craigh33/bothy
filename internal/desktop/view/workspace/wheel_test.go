//go:build desktop && go1.25

package workspace

import (
	"testing"
	"testing/synctest"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestWheelScroll(t *testing.T) {
	d := scaledDashboard(t, 150)
	m := d.model
	m.Selected, m.View = "api", app.Logs
	m.Snapshot.Rows = make([]status.Service, 100)
	m.Snapshot.Rows[0].Name = "api"
	m.Snapshot.Logs = make([]string, 1000)
	d.render()
	for _, list := range []*widget.List{d.table, d.details.output.List} {
		if list == d.details.output.List && d.panes.switcher.Visible() {
			test.Tap(d.panes.switcher)
		}
		list.ScrollToTop()
		pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(list)
		// Let the macOS overlay scrollbar's hide timer finish before the test
		// driver starts another layout. Its callbacks run without a UI event loop.
		synctest.Test(t, func(t *testing.T) {
			test.Scroll(d.window.Canvas(), pos.AddXY(8, 8), 0, -130)
		})
		if list.GetScrollOffset() <= 0 {
			t.Fatal("wheel did not scroll", list.Length())
		}
	}
}
