//go:build desktop

// Package settings manages personal display settings for the desktop application.
package settings

import (
	"slices"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/preferences"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	model "github.com/craigh33/bothy/internal/desktop/viewmodel/settings"
)

const dialogWidth, dialogHeight = 474, 490

// Apply installs display preferences, keeping safe defaults if the file cannot be loaded.
func Apply(gui fyne.App) error {
	file, err := preferences.Open()
	values := file.Values().Validated()
	i18n.SetLanguage(values.Language)
	gui.Settings().SetTheme(desktopTheme{theme.DefaultTheme(), values})
	return err
}

// Show opens a live preview. Each choice applies to every Bothy window.
func Show(window fyne.Window) {
	ShowWithLanguage(window, nil)
}

// ShowWithLanguage refreshes the caller once when the dialog closes in a different language.
func ShowWithLanguage(window fyne.Window, onChanged func()) {
	file, err := preferences.Open()
	if err != nil {
		dialog.ShowInformation(i18n.T("Could not load settings"), err.Error(), window)
		return
	}
	gui := fyne.CurrentApp()
	values := file.Values()
	initial := values.Language
	if current, ok := gui.Settings().Theme().(desktopTheme); ok {
		initial = current.Language
		if current.Appearance != values {
			i18n.SetLanguage(values.Language)
			gui.Settings().SetTheme(desktopTheme{theme.DefaultTheme(), values})
		}
	}
	panel := appearanceDialog{window: window, file: file, values: values, initial: initial, onChanged: onChanged}
	panel.show()
}

type appearanceDialog struct {
	file      preferences.File
	window    fyne.Window
	view      *dialog.CustomDialog
	values    model.Appearance
	initial   string
	onChanged func()
}

func (p *appearanceDialog) update(rebuild bool) {
	if err := p.file.Save(p.values); err != nil {
		p.values = p.file.Values()
		p.view.Hide()
		dialog.ShowInformation(i18n.T("Could not save settings"), err.Error(), p.window)
		return
	}
	fyne.CurrentApp().Settings().SetTheme(desktopTheme{theme.DefaultTheme(), p.values})
	if rebuild {
		i18n.SetLanguage(p.values.Language)
		old := p.view
		p.view = nil
		old.Hide()
		p.show()
		return
	}
	p.view.Resize(ui.DialogSize(p.window, dialogWidth, dialogHeight))
	for _, overlay := range p.window.Canvas().Overlays().List() {
		overlay.Refresh()
	}
}

func (p *appearanceDialog) show() {
	commit := func() { p.update(false) }
	modes := model.Modes()
	labels := []string{i18n.T("System"), i18n.T("Light"), i18n.T("Dark")}
	mode := widget.NewRadioGroup(labels, nil)
	mode.Required, mode.Horizontal = true, true
	mode.SetSelected(labels[slices.Index(modes, p.values.Mode)])
	mode.OnChanged = func(option string) {
		p.values.Mode = modes[slices.Index(labels, option)]
		commit()
	}
	themes := container.NewGridWithColumns(2,
		paletteSelect(i18n.T("Light theme"), model.LightThemes(), &p.values.Day, commit),
		paletteSelect(i18n.T("Dark theme"), model.DarkThemes(), &p.values.Night, commit),
	)
	sizes := container.NewGridWithColumns(2,
		sizeSelect(i18n.T("Interface text"), model.Scales(), "%", &p.values.Scale, commit),
		sizeSelect(i18n.T("Logs & terminal"), model.CodeSizes(), " px", &p.values.Code, commit),
	)
	languages := model.Languages()
	language := widget.NewSelect([]string{i18n.T("System"), "English (UK)", "Deutsch"}, nil)
	language.SetSelectedIndex(slices.Index(languages, p.values.Language))
	language.OnChanged = func(choice string) {
		next := languages[slices.Index(language.Options, choice)]
		if next != p.values.Language {
			p.values.Language = next
			p.update(true)
		}
	}
	content := container.NewVBox(
		container.NewBorder(nil, nil, widget.NewLabel(i18n.T("Mode")), nil, mode),
		themes, widget.NewSeparator(), sizes, selectionField(i18n.T("Language"), language, nil), preview(),
	)
	p.view = dialog.NewCustomWithoutButtons(i18n.T("Appearance"), container.NewVScroll(content), p.window)
	reset := ui.Button(i18n.T("Reset settings"), theme.ContentUndoIcon(), func() {
		p.values = model.Appearance{}.Validated()
		p.update(true)
	})
	done := widget.NewButton(i18n.T("Done"), p.view.Hide)
	done.Importance = widget.HighImportance
	p.view.SetButtons([]fyne.CanvasObject{reset, done})
	p.view.SetOnClosed(func() {
		if p.view != nil && p.onChanged != nil && p.initial != p.values.Language {
			p.onChanged()
		}
	})
	p.view.Resize(ui.DialogSize(p.window, dialogWidth, dialogHeight))
	p.view.Show()
}

func paletteSelect(title string, options []string, value *string, commit func()) fyne.CanvasObject {
	samples := container.NewHBox()
	draw := func() {
		p := colors(*value)
		samples.RemoveAll()
		const diameter = 13
		for _, c := range []shade{p.panel, p.rail, p.accent} {
			dot := canvas.NewRectangle(c)
			dot.CornerRadius = diameter / 2
			dot.StrokeColor, dot.StrokeWidth = p.border, 1
			dot.SetMinSize(fyne.NewSquareSize(diameter))
			samples.Add(container.NewCenter(dot))
		}
	}
	draw()
	pick := widget.NewSelect(options, nil)
	pick.SetSelected(*value)
	pick.OnChanged = func(choice string) {
		*value = choice
		draw()
		commit()
	}
	return selectionField(title, pick, samples)
}

func sizeSelect(title string, options []int, suffix string, value *int, commit func()) fyne.CanvasObject {
	choices := make([]string, len(options))
	for i, v := range options {
		choices[i] = strconv.Itoa(v) + suffix
	}
	pick := widget.NewSelect(choices, nil)
	pick.SetSelectedIndex(slices.Index(options, *value))
	pick.OnChanged = func(option string) {
		*value = options[slices.Index(choices, option)]
		commit()
	}
	return selectionField(title, pick, nil)
}

func selectionField(title string, pick *widget.Select, samples fyne.CanvasObject) fyne.CanvasObject {
	label := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	edge := canvas.NewRectangle(ui.Color(theme.ColorNameInputBorder))
	edge.CornerRadius = theme.InputRadiusSize() + 1
	input := container.NewStack(edge, container.New(layout.NewCustomPaddedLayout(1, 1, 1, 1), pick))
	return container.NewVBox(container.NewBorder(nil, nil, nil, samples, label), input)
}

func preview() fyne.CanvasObject {
	service := widget.NewLabelWithStyle("api", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	ready := widget.NewLabel(i18n.T("Ready"))
	ready.Importance = widget.SuccessImportance
	code := widget.NewLabelWithStyle("GET /health  200  2ms", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	code.SizeName = ui.SizeNameCode
	code.Wrapping = fyne.TextWrapBreak
	bg := canvas.NewRectangle(ui.Color(theme.ColorNameBackground))
	bg.CornerRadius = theme.InputRadiusSize()
	header := container.NewBorder(nil, nil, widget.NewIcon(theme.StorageIcon()), ready, service)
	return container.NewStack(bg, container.NewPadded(container.NewVBox(header, code)))
}
