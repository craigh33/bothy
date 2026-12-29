//go:build desktop

package tools

import (
	"path/filepath"
	"slices"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/workspace"
)

const outputFile = "output"

func (p *Panel) form(w workspace.Workspace, t app.Tool) {
	if t.ID == app.Init {
		p.project(w, t)
		return
	}
	values := map[string]string{}
	if len(t.Fields) == 0 {
		p.prepare(w, t, values, nil)
		return
	}

	fields, runtime := widget.NewForm(), widget.NewForm()
	const narrow = 700
	if p.Window.Canvas().Size().Width < narrow || theme.TextSize() > theme.DefaultTheme().Size(theme.SizeNameText) {
		fields.Orientation, runtime.Orientation = widget.Vertical, widget.Vertical
	}
	section := fields
	for _, field := range t.Fields {
		if field.Key == "runtime" {
			section = runtime
		}
		label := i18n.T(field.Label)
		if field.Required {
			label += " *"
		}
		input := p.field(field, values)
		if field.Hint != "" && len(field.Choices) == 0 {
			hint := field.Hint
			if t.ID != app.Source {
				hint = i18n.T(hint)
			}
			note := widget.NewLabel(hint)
			note.SizeName = theme.SizeNameCaptionText
			note.Wrapping = fyne.TextWrapWord
			input = container.NewVBox(input, note)
		}
		section.Append(label, input)
	}
	var content fyne.CanvasObject = container.NewVScroll(fields)
	if len(runtime.Items) > 0 {
		content = container.NewAppTabs(
			container.NewTabItem(i18n.T("Project"), content),
			container.NewTabItem(i18n.T("Runtime & cluster"), container.NewVScroll(runtime)),
		)
	}
	title := i18n.T(t.Title)
	if w.State.Name != "" && t.ID != app.OpenProject {
		title += " · " + w.State.String()
	}
	form := dialog.NewCustomWithoutButtons(title, content, p.Window)
	verb := i18n.T(t.Title)
	if t.Confirm != "" {
		verb = i18n.T("Review")
	}
	submit := widget.NewButton(verb, func() { p.prepare(w, t, values, form) })
	const fieldHeight, maxFormHeight, baseHeight = 70, 560, 210
	const formWidth = 625
	size := fyne.NewSize(formWidth, min(maxFormHeight, baseHeight+float32(len(t.Fields))*fieldHeight))
	p.showForm(form, submit, size)
}

func (p *Panel) showForm(form *dialog.CustomDialog, submit *widget.Button, size fyne.Size) *widget.Button {
	submit.Importance = widget.HighImportance
	cancel := widget.NewButton(i18n.T("Cancel"), form.Hide)
	size = ui.DialogSize(p.Window, size.Width, size.Height)
	form.SetButtons([]fyne.CanvasObject{cancel, submit})
	if form.MinSize().Width > size.Width {
		form.SetButtons([]fyne.CanvasObject{container.NewGridWithColumns(1, cancel, submit)})
	}
	form.Resize(size)
	form.Show()
	return cancel
}

func (p *Panel) field(f app.Field, values map[string]string) fyne.CanvasObject {
	values[f.Key] = f.Default
	if len(f.Choices) > 0 {
		choices := slices.Clone(f.Choices)
		switch f.Key {
		case "profile":
			choices[0] = i18n.T("Project default")
		case "runtime":
			choices[0] = i18n.T("Automatic")
		case "provider":
			choices[0] = i18n.T("All providers")
		case app.Mode, app.Published, "watch-config", "clone", "warnings", "previous":
			for i, s := range choices {
				choices[i] = i18n.T(s)
			}
		}
		if f.Choices[0] == "" && slices.Contains(choices[1:], choices[0]) {
			choices[0] = "—"
		}
		pick := widget.NewSelect(choices, func(s string) {
			if i := slices.Index(choices, s); i >= 0 {
				values[f.Key] = f.Choices[i]
			}
		})
		pick.SetSelectedIndex(max(0, slices.Index(f.Choices, f.Default)))
		return pick
	}
	entry := widget.NewEntry()
	switch f.Key {
	case outputFile:
		entry.SetPlaceHolder("backup.pgc")
	case imageName:
		entry.SetPlaceHolder("nginx:alpine")
	case containerPort:
		entry.SetPlaceHolder(i18n.T("Automatic"))
	case composeFile:
		entry.SetPlaceHolder("compose.yaml")
	case "directory":
		entry.SetPlaceHolder(i18n.T("Existing project directory"))
	}
	entry.OnChanged = func(s string) { values[f.Key] = s }
	entry.SetText(f.Default)
	return p.pathInput(f.Key, entry)
}

func (p *Panel) pathInput(key string, entry *widget.Entry) fyne.CanvasObject {
	switch key {
	case "directory", outputFile:
		selectFolder := func(folder fyne.ListableURI, err error) {
			if err != nil {
				dialog.ShowError(err, p.Window)
				return
			}
			if folder == nil {
				return
			}
			path := folder.Path()
			if key == outputFile {
				// A file-save picker would create or truncate the archive before confirmation.
				_, name := filepath.Split(entry.Text)
				path = filepath.Clean(path) + string(filepath.Separator) + name
			}
			entry.SetText(path)
			entry.CursorColumn = utf8.RuneCountInString(path)
			p.Window.Canvas().Focus(entry)
		}
		browse := ui.Button(
			i18n.T("Choose folder"),
			theme.FolderOpenIcon(),
			func() { dialog.ShowFolderOpen(selectFolder, p.Window) },
		)
		return container.NewBorder(nil, nil, nil, browse, entry)
	case "file", composeFile, "kubeconfig", "input":
		selectFile := func(reader fyne.URIReadCloser, err error) {
			if err != nil {
				dialog.ShowError(err, p.Window)
				return
			}
			if reader == nil {
				return
			}
			entry.SetText(reader.URI().Path())
			if err = reader.Close(); err != nil {
				dialog.ShowError(err, p.Window)
			}
		}
		browse := ui.Button(
			i18n.T("Choose file"),
			theme.FolderOpenIcon(),
			func() { dialog.ShowFileOpen(selectFile, p.Window) },
		)
		return container.NewBorder(nil, nil, nil, browse, entry)
	}
	return entry
}
