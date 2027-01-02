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

func TestProject(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	w := gui.NewWindow("Bothy")
	defer w.Close()
	w.Resize(fyne.NewSize(960, 720))
	w.Show()
	dir := t.TempDir()
	compose := []byte("services:\n  cache: {image: redis, ports: [6379], environment: {TOKEN: secret}}\n")
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), compose, 0600); err != nil {
		t.Fatal(err)
	}
	p := Panel{Window: w, Model: &workspace.Workspace{}}
	p.Show(app.Init)
	form := w.Canvas().Overlays().Top()
	entries, review, source := formControls(form)
	if source == nil || review == nil || source.Selected != "Dockerfile" ||
		entries["Existing project directory"] == nil ||
		entries["Automatic"] == nil {
		t.Fatal("missing source or directory controls")
	}
	entries["Existing project directory"].SetText(dir)
	entries["Automatic"].SetText("8080")
	source.SetSelected("Image")
	entries, _, _ = formControls(form)
	entries["nginx:alpine"].SetText("unrelated")
	source.SetSelected("Compose")
	entries, _, _ = formControls(form)
	if entry := entries["compose.yaml"]; entry == nil || entry.Size().Width <= 0 {
		t.Fatal("changing source left the compose entry hidden or collapsed")
	}
	test.Tap(review)
	if w.Canvas().Overlays().Top() != form {
		t.Fatal("accepted an empty Compose source")
	}
	entries["compose.yaml"].SetText("compose.yaml")
	test.Tap(review)
	if b, ok := w.Canvas().Focused().(*ui.Action); !ok || b.Text != "Cancel" {
		t.Fatal("review must focus Cancel")
	}
	var content strings.Builder
	for _, obj := range test.LaidOutObjects(w.Canvas().Overlays().Top()) {
		if label, ok := obj.(*widget.Label); ok {
			content.WriteString(label.Text)
		}
	}
	body := content.String()
	destination := filepath.Join(dir, ".bothy", "bothy.yaml")
	if !strings.Contains(body, destination) || !strings.Contains(body, "cache   redis   :6379") {
		t.Fatal(body)
	}
	for _, bad := range []string{"secret", "unrelated", "   8080"} {
		if strings.Contains(body, bad) {
			t.Fatalf("unexpected %q in review %s", bad, body)
		}
	}
	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview wrote bothy.yaml", err)
	}
}
