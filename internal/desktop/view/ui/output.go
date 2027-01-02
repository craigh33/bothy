//go:build desktop

package ui

import (
	"strings"

	"github.com/craigh33/bothy/internal/desktop/i18n"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const maxSingleLine = 4 << 10

// Transcript shows command output with a copy action and expandable lines.
func Transcript(window fyne.Window, title, body string) {
	body = strings.ToValidUTF8(body, "�")
	lines := strings.Split(body, "\n")
	const dialogWidth, dialogHeight = 740, 470
	size := DialogSize(window, dialogWidth, dialogHeight)
	var content fyne.CanvasObject
	if len(lines) == 1 && len(body) <= maxSingleLine {
		l := widget.NewLabelWithStyle(body, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
		l.SizeName = SizeNameCode
		l.Selectable = true
		l.Wrapping = fyne.TextWrapWord
		content = container.NewVScroll(l)
		const lineHeight = 260
		size = DialogSize(window, dialogWidth, lineHeight)
	} else {
		output := NewLogView(func(line string) {
			if len(lines) > 1 {
				Transcript(window, i18n.T("Output"), line)
			}
		})
		output.SetLines(lines, true)
		content = output.Content
	}
	show := NewDialog(title, content, window)
	copyButton := Button(
		i18n.T("Copy output"), theme.ContentCopyIcon(),
		func() { fyne.CurrentApp().Clipboard().SetContent(body) },
	)
	show.SetActions(size, copyButton, Button(i18n.T("Close"), nil, show.Hide))
	show.Show()
}

// LogPreviewBytes limits shaping for one visible line.
const LogPreviewBytes = 512
