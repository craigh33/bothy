//go:build desktop

package workspace

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/view/settings"
)

type windowWithoutMonitor struct {
	fyne.Window

	centered bool
}

func (w *windowWithoutMonitor) CenterOnScreen() { w.centered = true }

func TestDashboardWithoutMonitor(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	w := &windowWithoutMonitor{Window: gui.NewWindow("Bothy")}
	defer w.Close()
	d := newDashboard(t.Context(), w, app.Client{Home: t.TempDir()}, "dev")
	defer d.model.Close()
	w.Show()
	if w.centered {
		t.Fatal("centering the window requires an active monitor")
	}
}

func TestDashboard(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	w := gui.NewWindow("Bothy")
	defer w.Close()
	client := app.Client{Home: t.TempDir()}
	d := newDashboard(t.Context(), w, client, "dev")
	defer d.model.Close()
	w.Show()
	if !d.welcome.Visible() || d.workspace.Visible() {
		t.Fatal("expected a welcome screen")
	}
	file := filepath.Join(client.Home, "bothy.yaml")
	const spec = "name: shop\nprojects: {api: {image: nginx}, worker: {image: nginx, deploy: false}}"
	if err := os.WriteFile(file, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	project, err := app.Project(client.Home, file, "preview")
	if err != nil {
		t.Fatal(err)
	}
	m := d.model
	m.Current, m.Selected = project, "api"
	m.Selection, err = app.OpenSelection(project)
	if err != nil {
		t.Fatal(err)
	}
	d.render()
	w.Resize(fyne.NewSize(990, 660))
	if d.welcome.Visible() || !d.workspace.Visible() || d.name.Text != "shop" || d.environments.Text != "preview" ||
		!d.apply.Disabled() {
		t.Fatal("wrong initial dashboard state")
	}
	if len(d.rows) != 2 || d.rows[1].Enabled || d.rows[1].State != "Not running" {
		t.Fatalf("missing disabled service: %+v", d.rows)
	}
	// Exercise the switch inside the recycled list item, including the hit target.
	rowHeight := columns{}.MinSize(nil).Height
	worker := gui.Driver().
		AbsolutePositionForObject(d.table).
		AddXY(d.table.Size().Width-trackWidth, rowHeight+theme.Padding()+rowHeight/2)
	test.TapCanvas(w.Canvas(), worker)
	if d.apply.Disabled() || !d.launch.Disabled() || !d.rows[1].Edited ||
		!d.pending.Visible() || d.apply.Text != "Save for next start" {
		t.Fatal("pending edits did not update the controls", d.summary.Text)
	}
	pos := gui.Driver().AbsolutePositionForObject(d.apply)
	size := d.apply.Size()
	screenshot := w.Canvas().Capture()
	bounds := image.Rect(int(pos.X), int(pos.Y), int(pos.X+size.Width), int(pos.Y+size.Height))
	if bounds.Empty() || !bounds.In(screenshot.Bounds()) {
		t.Fatalf("apply button %v outside dashboard %v", bounds, screenshot.Bounds())
	}
	d.services.search.Show()
	d.services.search.SetText("worker")
	if len(d.rows) != 1 || d.rows[0].Selection != 1 || !strings.Contains(d.summary.Text, "worker") {
		t.Fatal("filtered rows lost their selection index or hid changes")
	}
	d.services.search.SetText("")
	m.Current.State.WatchConfig = true
	m.Current.State.Phase = "watching"
	d.render()
	if d.apply.Text != "Save for next start" {
		t.Fatal("changed timing of an existing draft")
	}
	m.Current.State.Phase = "failed"
	d.render()
	if !d.pending.Visible() || d.apply.Text != "Save for next start" {
		t.Fatal("failed watch still shown as active")
	}
	d.tools.Show("")
	if w.Canvas().Overlays().Top() == nil {
		t.Fatal("should warn about pending changes")
	}
}

func TestLaunchMenu(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	w := gui.NewWindow("Bothy")
	defer w.Close()
	d := newDashboard(t.Context(), w, app.Client{Home: t.TempDir()}, "dev")
	defer d.model.Close()
	w.Show()
	d.tools.Show("")
	if w.Canvas().Overlays().Top() == nil || w.Canvas().Focused() == nil {
		t.Fatal("tool search did not open with focus")
	}
}
