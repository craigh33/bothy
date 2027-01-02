//go:build desktop

package tools

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

func TestSnapshotReview(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	w := gui.NewWindow("Bothy")
	defer w.Close()
	w.Resize(fyne.NewSize(960, 720))
	w.Show()

	dir := t.TempDir()
	project := filepath.Join(dir, "bothy.yaml")
	if err := os.WriteFile(project, []byte("name: shop\nprojects: {api: {image: nginx}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	current, err := app.Project(t.TempDir(), project, "")
	if err != nil {
		t.Fatal(err)
	}
	current.State.Namespace = current.Namespace
	p := Panel{Window: w, Model: &workspace.Workspace{Current: current, Selected: "postgres"}}
	p.Show(app.SnapshotDB)
	form := w.Canvas().Overlays().Top()
	entries, review, _ := formControls(form)
	archive := entries["backup.pgc"]
	if archive == nil || review == nil {
		t.Fatal("snapshot form missing output or review")
	}
	archive.SetText("backup.pgc")
	test.Tap(review)
	want := filepath.Join(filepath.Dir(current.File), "backup.pgc")
	var cancel *ui.Action
	var found bool
	for _, obj := range test.LaidOutObjects(w.Canvas().Overlays().Top()) {
		switch item := obj.(type) {
		case *widget.Label:
			found = found || strings.Contains(item.Text, want)
		case *ui.Action:
			if item.Text == "Cancel" {
				cancel = item
			}
		}
	}
	if !found || cancel == nil {
		t.Fatalf("expected confirmation with %s and a cancel button", want)
	}
	test.Tap(cancel)
	if w.Canvas().Overlays().Top() != form || archive.Text != "backup.pgc" {
		t.Fatal("cancel did not preserve the original form")
	}
	if _, err = os.Stat(want); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("review touched the snapshot destination")
	}
}

func formControls(form fyne.CanvasObject) (map[string]*widget.Entry, *ui.Action, *widget.RadioGroup) {
	var source *widget.RadioGroup
	var review *ui.Action
	entries := map[string]*widget.Entry{}
	for _, obj := range test.LaidOutObjects(form) {
		switch item := obj.(type) {
		case *widget.RadioGroup:
			source = item
		case *widget.Entry:
			entries[item.PlaceHolder] = item
		case *ui.Action:
			if item.Text == "Review" {
				review = item
			}
		}
	}
	return entries, review, source
}

func TestShowForm(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	w := test.NewWindow(widget.NewLabel(""))
	defer w.Close()
	w.Resize(fyne.NewSize(760, 620))
	panel := Panel{Window: w}
	for _, tc := range []struct {
		width float32
		stack bool
	}{{610, false}, {280, true}} {
		form := ui.NewDialog("Review", widget.NewLabel("Change"), w)
		submit := ui.Button("Projekt oder Umgebung öffnen", nil, nil)
		cancel := panel.showForm(form, submit, fyne.NewSize(tc.width, 360))
		if cancel.Size().Height != submit.Size().Height || form.MinSize().Width > tc.width {
			t.Errorf("actions must have equal heights and fit: %v %v %v", cancel.Size(), submit.Size(), form.MinSize())
		}
		if stacked := fyne.CurrentApp().
			Driver().
			AbsolutePositionForObject(submit).
			Y > fyne.CurrentApp().
			Driver().
			AbsolutePositionForObject(cancel).
			Y; stacked != tc.stack {
			t.Errorf("unexpected layout for %.0fpx: %v %v", tc.width, submit.Position(), cancel.Position())
		}
		form.Hide()
	}
}
