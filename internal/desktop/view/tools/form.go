//go:build desktop

package tools

import (
	"cmp"
	"path/filepath"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/workspace"
)

func (p *Panel) form(w workspace.Workspace, t app.Tool) {
	values := map[string]string{}
	if len(t.Fields) == 0 {
		p.prepare(w, t, values, nil)
		return
	}
	info := widget.NewLabel(t.Description)
	info.Wrapping = fyne.TextWrapWord
	fields, runtime := widget.NewForm(), widget.NewForm()
	section := fields
	for _, field := range t.Fields {
		if field.Key == "runtime" {
			section = runtime
		}
		label := field.Label
		if field.Required {
			label += " *"
		}
		item := widget.NewFormItem(label, p.field(field, values))
		item.HintText = field.Hint
		section.AppendItem(item)
	}
	var content fyne.CanvasObject = container.NewVScroll(fields)
	if len(runtime.Items) > 0 {
		content = container.NewAppTabs(
			container.NewTabItem("Project", content),
			container.NewTabItem("Runtime & cluster", container.NewVScroll(runtime)),
		)
	}
	title := t.Title
	if w.State.Name != "" && t.ID != app.OpenProject && t.ID != app.Init {
		title += " · " + w.State.String()
	}
	form := dialog.NewCustomWithoutButtons(title, container.NewBorder(info, nil, nil, nil, content), p.Window)
	verb := "Run"
	if t.Confirm != "" {
		verb = "Review"
	}
	submit := widget.NewButton(verb, func() { p.prepare(w, t, values, form) })
	submit.Importance = widget.HighImportance
	form.SetButtons([]fyne.CanvasObject{widget.NewButton("Cancel", form.Hide), submit})
	const fieldHeight, maxFormHeight, baseHeight = 70, 560, 210
	const formWidth = 625
	form.Resize(fyne.NewSize(formWidth, min(maxFormHeight, baseHeight+float32(len(t.Fields))*fieldHeight)))
	form.Show()
}

func (p *Panel) field(f app.Field, values map[string]string) fyne.CanvasObject {
	values[f.Key] = f.Default
	if len(f.Choices) > 0 {
		choices := append([]string{}, f.Choices...)
		if choices[0] == "" {
			choices[0] = "—"
		}
		pick := widget.NewSelect(choices, func(s string) {
			if s == "—" {
				s = ""
			}
			values[f.Key] = s
		})
		pick.SetSelected(cmp.Or(f.Default, choices[0]))
		return pick
	}
	entry := widget.NewEntry()
	entry.SetPlaceHolder(f.Label)
	entry.OnChanged = func(s string) { values[f.Key] = s }
	entry.SetText(f.Default)
	return p.pathInput(f.Key, entry)
}

func (p *Panel) pathInput(key string, entry *widget.Entry) fyne.CanvasObject {
	switch key {
	case "directory", "output":
		selectFolder := func(folder fyne.ListableURI, err error) {
			if err != nil {
				dialog.ShowError(err, p.Window)
				return
			}
			if folder == nil {
				return
			}
			path := folder.Path()
			if key == "output" {
				// A file-save picker would create or truncate the archive before confirmation.
				_, name := filepath.Split(entry.Text)
				path = filepath.Clean(path) + string(filepath.Separator) + name
			}
			entry.SetText(path)
			entry.CursorColumn = utf8.RuneCountInString(path)
			p.Window.Canvas().Focus(entry)
		}
		browse := ui.Button("", theme.FolderOpenIcon(), func() { dialog.ShowFolderOpen(selectFolder, p.Window) })
		return container.NewBorder(nil, nil, nil, browse, entry)
	case "file", "compose", "kubeconfig", "input":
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
		browse := ui.Button("", theme.FolderOpenIcon(), func() { dialog.ShowFileOpen(selectFile, p.Window) })
		return container.NewBorder(nil, nil, nil, browse, entry)
	}
	return entry
}
