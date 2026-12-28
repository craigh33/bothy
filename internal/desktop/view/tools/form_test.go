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
	entries := map[string]*widget.Entry{}
	buttons := map[string]*widget.Button{}
	for _, obj := range test.LaidOutObjects(form) {
		switch item := obj.(type) {
		case *widget.Entry:
			entries[item.PlaceHolder] = item
		case *widget.Button:
			buttons[item.Text] = item
		}
	}
	archive, review := entries["Output file"], buttons["Review"]
	if archive == nil || review == nil {
		t.Fatal("snapshot form missing output or review")
	}
	archive.SetText("backup.pgc")
	test.Tap(review)
	want := filepath.Join(filepath.Dir(current.File), "backup.pgc")
	var cancel *widget.Button
	var found bool
	for _, obj := range test.LaidOutObjects(w.Canvas().Overlays().Top()) {
		switch item := obj.(type) {
		case *widget.Label:
			found = found || strings.Contains(item.Text, want)
		case *widget.Button:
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
