//go:build desktop

package tools

import (
	"maps"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/workspace"
)

const (
	composeSource = "Compose"
	composeFile   = "compose"
	imageName     = "image"
	containerPort = "port"
)

func (p *Panel) project(w workspace.Workspace, tool app.Tool) {
	values := map[string]string{}
	fields := map[string]fyne.CanvasObject{}
	for _, field := range tool.Fields {
		label := widget.NewLabel(i18n.T(field.Label))
		label.TextStyle.Bold = true
		fields[field.Key] = container.NewVBox(label, p.field(field, values))
	}
	optional := widget.NewLabel(i18n.T("Separate names with commas. Connect applies to one service."))
	optional.Wrapping = fyne.TextWrapWord
	optional.SizeName = theme.SizeNameCaptionText
	advanced := widget.NewAccordion(
		widget.NewAccordionItem(i18n.T("Advanced"), container.NewVBox(fields["addons"], fields["connect"], optional)),
	)
	problem := widget.NewLabel("")
	problem.Wrapping = fyne.TextWrapWord
	problem.Importance = widget.DangerImportance
	problem.Hide()
	image := i18n.T("Image")
	source := widget.NewRadioGroup([]string{"Dockerfile", image, composeSource}, nil)
	source.Required = true
	source.Horizontal = true
	const width, height = 625, 560
	source.Horizontal = source.MinSize().Width+theme.Padding()*4 < min(width, p.Window.Canvas().Size().Width)
	content := container.NewVBox(
		fields["directory"],
		source,
		fields[imageName],
		fields[composeFile],
		fields[containerPort],
		advanced,
	)
	source.OnChanged = func(s string) {
		problem.Hide()
		fields[imageName].Hide()
		fields[composeFile].Hide()
		fields[containerPort].Show()
		switch s {
		case image:
			fields[imageName].Show()
		case composeSource:
			fields[composeFile].Show()
			fields[containerPort].Hide()
		}
		content.Refresh()
	}
	source.SetSelected("Dockerfile")
	form := ui.NewDialog(
		i18n.T(tool.Title),
		container.NewBorder(nil, problem, nil, nil, container.NewVScroll(container.NewPadded(content))),
		p.Window,
	)
	review := ui.Button(i18n.T("Review"), nil, func() {
		input := maps.Clone(values)
		for _, key := range []string{imageName, composeFile, containerPort} {
			if !fields[key].Visible() {
				delete(input, key)
			}
		}
		if source.Selected == image && strings.TrimSpace(input[imageName]) == "" {
			problem.SetText(i18n.T("%s is required", image))
			problem.Show()
			return
		}
		if source.Selected == composeSource && strings.TrimSpace(input[composeFile]) == "" {
			problem.SetText(i18n.T("%s is required", i18n.T("Compose file")))
			problem.Show()
			return
		}
		problem.Hide()
		p.prepare(w, tool, input, form)
	})
	p.showForm(form, review, fyne.NewSize(width, height))
}
