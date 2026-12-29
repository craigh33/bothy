//go:build desktop

package settings

import (
	"slices"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	model "github.com/craigh33/bothy/internal/desktop/viewmodel/settings"
)

func TestApply(t *testing.T) {
	gui := test.NewTempApp(t)
	prefs := gui.Preferences()
	prefs.SetString(languageKey, "de")
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	prefs.SetString(dayKey, model.Heather)
	prefs.SetString(nightKey, model.Peat)
	prefs.SetInt(scaleKey, 200)
	prefs.SetInt(codeKey, 16)
	Apply(gui)
	if i18n.T("Ready") != "Bereit" {
		t.Fatal("saved language missing at launch")
	}
	th := gui.Settings().Theme()
	if th.Color(theme.ColorNameBackground, theme.VariantLight) != colors(model.Heather).base ||
		th.Color(theme.ColorNameBackground, theme.VariantDark) != colors(model.Peat).base {
		t.Fatal("system variant did not select the saved palettes")
	}
	for _, size := range []fyne.ThemeSizeName{theme.SizeNameText, theme.SizeNameCaptionText, theme.SizeNameHeadingText, theme.SizeNameSubHeadingText, theme.SizeNameInlineIcon} {
		if th.Size(size) != 2*theme.DefaultTheme().Size(size) {
			t.Fatalf("unexpected size for %s", size)
		}
	}
	if th.Size(ui.SizeNameCode) != 16 {
		t.Fatal("interface zoom changed log size")
	}
	prefs.SetString(modeKey, model.Dark)
	Apply(gui)
	if gui.Settings().Theme().Color(theme.ColorNameBackground, theme.VariantLight) != colors(model.Peat).base {
		t.Fatal("manual mode ignored")
	}
}

type controls struct {
	mode        *widget.RadioGroup
	language    *widget.Select
	reset, done *widget.Button
	selects     []*widget.Select
}

func (c *controls) visit(obj fyne.CanvasObject) {
	switch x := obj.(type) {
	case *widget.RadioGroup:
		c.mode = x
	case *widget.Select:
		if slices.Contains(x.Options, "Deutsch") {
			c.language = x
		} else {
			c.selects = append(c.selects, x)
		}
	case *widget.Button:
		switch x.Text {
		case i18n.T("Reset settings"):
			c.reset = x
		case i18n.T("Done"):
			c.done = x
		}
	case fyne.Widget:
		for _, child := range test.WidgetRenderer(x).Objects() {
			c.visit(child)
		}
	case *fyne.Container:
		for _, child := range x.Objects {
			c.visit(child)
		}
	}
}
func TestShowWithLanguage(t *testing.T) {
	gui := test.NewTempApp(t)
	gui.Preferences().SetString(languageKey, "en-GB")
	Apply(gui)
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	window := test.NewTempWindow(t, widget.NewLabel("Bothy"))
	window.Resize(fyne.NewSize(820, 620))
	changes := 0
	ShowWithLanguage(window, func() { changes++ })
	var c controls
	findControls := func() {
		t.Helper()
		c = controls{}
		c.visit(window.Canvas().Overlays().Top())
		if c.reset == nil || c.done == nil || c.mode == nil || c.language == nil {
			t.Fatal("missing translated controls")
		}
	}
	findControls()
	c.mode.SetSelected("Dark")
	for _, pick := range c.selects {
		pick.SetSelectedIndex(len(pick.Options) - 1)
	}
	c.language.SetSelected("Deutsch")
	findControls()
	want := model.Appearance{
		Mode:     model.Dark,
		Day:      model.Heather,
		Night:    model.Peat,
		Scale:    200,
		Code:     26,
		Language: "de",
	}
	if got := read(gui.Preferences()); got != want {
		t.Fatalf("preferences %v, want %v", got, want)
	}
	if changes != 0 || c.mode.Selected != "Dunkel" || c.done.Text != "Fertig" {
		t.Fatal("expected translated preview before dismissal")
	}
	overlay := window.Canvas().Overlays().Top()
	if area := window.Canvas().Size(); overlay.MinSize().Width > area.Width || overlay.MinSize().Height > area.Height {
		t.Fatalf("dialog minimum %v exceeds available space %v", overlay.MinSize(), area)
	}
	pos := gui.Driver().AbsolutePositionForObject(c.done)
	if pos.Y+c.done.Size().Height > window.Canvas().Size().Height ||
		pos.X+c.done.Size().Width > window.Canvas().Size().Width {
		t.Fatalf("Done button outside dialog at %v", pos)
	}
	test.Tap(c.done)
	if changes != 1 || window.Canvas().Overlays().Top() != nil {
		t.Fatal("did not refresh after closing")
	}
	ShowWithLanguage(window, func() { changes++ })
	findControls()
	c.language.SetSelected("English (UK)")
	findControls()
	c.language.SetSelected("Deutsch")
	findControls()
	test.Tap(c.done)
	if changes != 1 {
		t.Fatal("refreshed after restoring the original language")
	}
	ShowWithLanguage(window, func() { changes++ })
	findControls()
	test.Tap(c.reset)
	findControls()
	if got := read(gui.Preferences()); got != (model.Appearance{}).Validated() {
		t.Fatal(got)
	}
	if changes != 1 {
		t.Fatal("refresh called before closing")
	}
	test.Tap(c.done)
	if changes != 2 {
		t.Fatal("did not refresh after resetting the language")
	}
}
