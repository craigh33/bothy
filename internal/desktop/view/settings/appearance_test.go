//go:build desktop

package settings

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/preferences"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	model "github.com/craigh33/bothy/internal/desktop/viewmodel/settings"
)

func TestApply(t *testing.T) {
	gui := test.NewTempApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	file, err := preferences.Open()
	if err != nil {
		t.Fatal(err)
	}
	values := model.Appearance{
		Mode:     model.System,
		Day:      model.Heather,
		Night:    model.Peat,
		Scale:    200,
		Code:     16,
		Language: "de",
	}
	if err := file.Save(values); err != nil {
		t.Fatal(err)
	}
	if err := Apply(gui); err != nil {
		t.Fatal(err)
	}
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
	values.Mode = model.Dark
	if err := file.Save(values); err != nil {
		t.Fatal(err)
	}
	if err := Apply(gui); err != nil {
		t.Fatal(err)
	}
	if gui.Settings().Theme().Color(theme.ColorNameBackground, theme.VariantLight) != colors(model.Peat).base {
		t.Fatal("manual mode ignored")
	}
}

func TestApplyInvalid(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	dir := filepath.Join(root, "bothy")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "desktop.yaml")
	const source = "futureOption: false"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	gui := test.NewTempApp(t)
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	if err := Apply(gui); err == nil {
		t.Fatal("expected invalid settings error")
	}
	if th, ok := gui.Settings().Theme().(desktopTheme); !ok || th.Appearance != (model.Appearance{}).Validated() {
		t.Fatal("did not apply defaults")
	}
	window := test.NewTempWindow(t, widget.NewLabel("Bothy"))
	Show(window)
	if window.Canvas().Overlays().Top() == nil {
		t.Fatal("no load error shown")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != source {
		t.Fatal(string(got), err)
	}
}

func TestShowConcurrentEdit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	gui := test.NewTempApp(t)
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	if err := Apply(gui); err != nil {
		t.Fatal(err)
	}
	window := test.NewTempWindow(t, widget.NewLabel("Bothy"))
	Show(window)
	var c controls
	c.find(t, window)
	overlay := window.Canvas().Overlays().Top()
	file, err := preferences.Open()
	if err != nil {
		t.Fatal(err)
	}
	next := file.Values()
	next.Scale = 125
	if err := file.Save(next); err != nil {
		t.Fatal(err)
	}
	c.mode.SetSelected(i18n.T("Dark"))
	if top := window.Canvas().Overlays().Top(); top == nil || top == overlay {
		t.Fatal("no save error shown")
	}
	if th, ok := gui.Settings().Theme().(desktopTheme); !ok || th.Mode != model.System {
		t.Fatal("applied failed change")
	}
	if got, err := preferences.Open(); err != nil || got.Values() != next {
		t.Fatal(got.Values(), err)
	}
}

type controls struct {
	mode     *widget.RadioGroup
	language *widget.Select
	reset    *ui.Action
	done     *ui.Action
	selects  []*widget.Select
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
	case *ui.Action:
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

func (c *controls) find(t *testing.T, window fyne.Window) {
	t.Helper()
	*c = controls{}
	c.visit(window.Canvas().Overlays().Top())
	if c.reset == nil || c.done == nil || c.mode == nil || c.language == nil {
		t.Fatal("missing translated controls")
	}
}

func TestShowWithLanguage(t *testing.T) {
	gui := test.NewTempApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	file, err := preferences.Open()
	if err != nil {
		t.Fatal(err)
	}
	values := file.Values()
	values.Language = "en-GB"
	if err := file.Save(values); err != nil {
		t.Fatal(err)
	}
	if err := Apply(gui); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	window := test.NewTempWindow(t, widget.NewLabel("Bothy"))
	window.Resize(fyne.NewSize(820, 620))
	changes := 0
	ShowWithLanguage(window, func() { changes++ })
	var c controls
	c.find(t, window)
	c.mode.SetSelected("Dark")
	for _, pick := range c.selects {
		pick.SetSelectedIndex(len(pick.Options) - 1)
	}
	c.language.SetSelected("Deutsch")
	c.find(t, window)
	want := model.Appearance{
		Mode:     model.Dark,
		Day:      model.Heather,
		Night:    model.Peat,
		Scale:    200,
		Code:     26,
		Language: "de",
	}
	if got, err := preferences.Open(); err != nil || got.Values() != want {
		t.Fatalf("preferences %v, want %v, error %v", got.Values(), want, err)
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
	c.find(t, window)
	c.language.SetSelected("English (UK)")
	c.find(t, window)
	c.language.SetSelected("Deutsch")
	c.find(t, window)
	test.Tap(c.done)
	if changes != 1 {
		t.Fatal("refreshed after restoring the original language")
	}
	ShowWithLanguage(window, func() { changes++ })
	c.find(t, window)
	test.Tap(c.reset)
	c.find(t, window)
	if got, err := preferences.Open(); err != nil || got.Values() != (model.Appearance{}).Validated() {
		t.Fatal(got.Values(), err)
	}
	if changes != 1 {
		t.Fatal("refresh called before closing")
	}
	test.Tap(c.done)
	if changes != 2 {
		t.Fatal("did not refresh after resetting the language")
	}
}
