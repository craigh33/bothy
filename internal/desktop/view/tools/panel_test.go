//go:build desktop

package tools

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

func TestPaletteKeys(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	i18n.SetLanguage("de")
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	old := widget.NewEntry()
	w := test.NewWindow(old)
	defer w.Close()
	w.Resize(fyne.NewSize(960, 720))
	canvas := w.Canvas()
	canvas.Focus(old)
	p := Panel{Window: w, Model: &workspace.Workspace{}}
	p.Show("")
	search, ok := canvas.Focused().(*commandSearch)
	if !ok {
		t.Fatalf("focus is %T", canvas.Focused())
	}
	search.SetText("nicht verfügbar")
	search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if canvas.Focused() != search {
		t.Fatal("enter without matches changed focus")
	}
	search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if canvas.Focused() != old {
		t.Fatal("escape did not restore previous focus")
	}
	p.Show("")
	search = canvas.Focused().(*commandSearch)
	search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	for _, obj := range test.LaidOutObjects(canvas.Overlays().Top()) {
		if b, ok := obj.(*ui.Action); ok && b.Text == "Prüfen" {
			return
		}
	}
	t.Fatal("expected the selected create-project form")
}

func TestPaletteCommandWidth(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	w := test.NewWindow(widget.NewLabel(""))
	defer w.Close()
	w.Resize(fyne.NewSize(800, 620))
	panel := Panel{Window: w, Model: &workspace.Workspace{}}
	panel.Show("")
	for _, obj := range test.LaidOutObjects(w.Canvas().Overlays().Top()) {
		if item, ok := obj.(*widget.Label); ok && item.Text == "providers" {
			if item.Size().Width < item.MinSize().Width {
				t.Fatal("command alias clipped", item.Size(), item.MinSize())
			}
			return
		}
	}
	t.Fatal("no command alias")
}

func TestFieldChoice(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	i18n.SetLanguage("de")
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	panel := Panel{}
	for _, tc := range []struct {
		key, selected string
		choices       []string
	}{
		{"profile", "Ready", []string{"", "Ready"}},
		{"runtime", "orbstack", []string{"", "orbstack"}},
		{app.Mode, "lokal", []string{"default", "local", "published"}},
		{"watch-config", "ja", []string{"no", "yes"}},
	} {
		values := map[string]string{}
		field := app.Field{Key: tc.key, Choices: tc.choices}
		var pick *widget.Select
		for _, obj := range test.LaidOutObjects(panel.field(field, values)) {
			if s, ok := obj.(*widget.Select); ok {
				pick = s
			}
		}
		if pick == nil {
			t.Fatal("missing selector")
		}
		pick.SetSelected(tc.selected)
		if got := values[tc.key]; got != tc.choices[1] {
			t.Errorf("translated %s payload: %q", tc.key, got)
		}
		pick.SetSelectedIndex(0)
		if got := values[tc.key]; got != tc.choices[0] {
			t.Errorf("lost %s default: %q", tc.key, got)
		}
	}
}
