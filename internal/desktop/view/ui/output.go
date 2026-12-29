//go:build desktop

package ui

import (
	"strings"

	"github.com/craigh33/bothy/internal/desktop/i18n"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const maxSingleLine = 4 << 10

// Transcript shows command output with a copy action and expandable lines.
func Transcript(window fyne.Window, title, body string) {
	body = strings.ToValidUTF8(body, "�")
	lines := strings.Split(body, "\n")
	list := OutputList(&lines, false)
	list.OnSelected = func(i int) {
		list.UnselectAll()
		if i >= 0 && i < len(lines) {
			if len(lines[i]) > maxSingleLine {
				dialog.ShowConfirm(i18n.T("Long line"), i18n.T("Copy the full line to the clipboard?"), func(ok bool) {
					if ok {
						fyne.CurrentApp().Clipboard().SetContent(lines[i])
					}
				}, window)
				return
			}
			Transcript(window, i18n.T("Output"), lines[i])
		}
	}
	if len(lines) == 1 && len(body) <= maxSingleLine {
		l := widget.NewLabelWithStyle(body, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
		l.SizeName = SizeNameCode
		l.Selectable = true
		l.Wrapping = fyne.TextWrapBreak
		show := dialog.NewCustom(title, i18n.T("Close"), container.NewVScroll(l), window)
		const dialogWidth, dialogHeight = 640, 310
		show.Resize(DialogSize(window, dialogWidth, dialogHeight))
		show.Show()
		return
	}
	copyButton := Button(
		i18n.T("Copy output"),
		theme.ContentCopyIcon(),
		func() { fyne.CurrentApp().Clipboard().SetContent(body) },
	)
	show := dialog.NewCustom(
		title,
		i18n.T("Close"),
		container.NewBorder(container.NewHBox(layout.NewSpacer(), copyButton), nil, nil, nil, list),
		window,
	)
	const dialogWidth, dialogHeight = 740, 470
	show.Resize(DialogSize(window, dialogWidth, dialogHeight))
	show.Show()
}

// LogPreviewBytes limits text shaping for each visible log entry.
const LogPreviewBytes = 512

// OutputList renders only visible lines while retaining full text for copying.
func OutputList(rows *[]string, selectable bool) *widget.List {
	list := widget.NewList(func() int { return len(*rows) }, func() fyne.CanvasObject {
		line := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
		line.Selectable = selectable
		line.SizeName = SizeNameCode
		line.Truncation = fyne.TextTruncateEllipsis
		return line
	}, func(i widget.ListItemID, item fyne.CanvasObject) {
		if line, ok := item.(*widget.Label); ok {
			// Fyne shapes the entire label before truncating to the viewport.
			// Keep full rows for the clipboard and bound only the preview.
			text := (*rows)[i]
			if len(text) > LogPreviewBytes {
				text = strings.ToValidUTF8(text[:LogPreviewBytes], "") + "…"
			}
			if line.Text != text {
				line.SetText(text)
			}
		}
	})
	list.HideSeparators = true
	return list
}
