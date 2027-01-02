//go:build desktop

package ui

import (
	"strings"

	"github.com/craigh33/bothy/internal/desktop/viewmodel/session"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Preserve whitespace and only style recognisable fields in the visible preview.
func logSegments(line string, compact bool) []widget.RichTextSegment {
	if compact && len(line) > session.MaxRowBytes {
		line = strings.ToValidUTF8(line[:session.MaxRowBytes], "") + "…"
	}
	style := widget.RichTextStyle{Inline: true, SizeName: SizeNameCode, TextStyle: fyne.TextStyle{Monospace: true}}
	var segments []widget.RichTextSegment
	const maxSegments = 16
	for {
		if len(segments) == maxSegments {
			style.ColorName = theme.ColorNameForeground
			return append(segments, &widget.TextSegment{Text: line, Style: style})
		}
		end := strings.IndexAny(line, " \t")
		if end < 0 {
			end = len(line)
		}
		word := line[:end]
		spaces := len(line[end:]) - len(strings.TrimLeft(line[end:], " \t"))
		style.ColorName = tokenColor(word)
		segments = append(segments, &widget.TextSegment{Text: line[:end+spaces], Style: style})
		line = line[end+spaces:]
		if line == "" {
			return segments
		}
	}
}

func tokenColor(word string) fyne.ThemeColorName {
	switch strings.TrimPrefix(word, `"`) {
	case "INFO", "DEBUG", "TRACE", "POST", "PUT", "PATCH":
		return ColorNameInfo
	case "ERROR", "FATAL", "DELETE":
		return theme.ColorNameError
	case "WARN", "WARNING":
		return theme.ColorNameWarning
	case "GET", "HEAD":
		return theme.ColorNameSuccess
	}
	const timeWidth = 8
	if len(word) > len("2006-01-02T15:04:05") && word[10] == 'T' && word[13] == ':' {
		return theme.ColorNamePlaceHolder
	}
	if len(word) >= timeWidth && word[2] == ':' && word[5] == ':' {
		return theme.ColorNamePlaceHolder
	}
	if len(word) == 3 && strings.Trim(word, "0123456789") == "" {
		switch word[0] {
		case '2':
			return theme.ColorNameSuccess
		case '4':
			return theme.ColorNameWarning
		case '5':
			return theme.ColorNameError
		}
	}
	return theme.ColorNameForeground
}

func (p *LogView) outputList() *widget.List {
	list := ItemList(func() int { return len(p.Lines) }, func() (fyne.CanvasObject, func(int)) {
		text := widget.NewRichText(logSegments(" ", false)...)
		text.Truncation = fyne.TextTruncateEllipsis
		previous := ""
		// Keep a single baseline in each virtual row, including blank records.
		pad := -theme.Padding()
		item := container.New(layout.NewCustomPaddedLayout(pad, pad, 0, 0), text)
		return item, func(i int) {
			line := p.Lines[i]
			if i > 0 && len(p.SourceRows) > i && p.SourceRows[i] == p.SourceRows[i-1] {
				line = "  " + line
			}
			if line == previous {
				return
			}
			previous = line
			text.Segments = logSegments(line, !p.wrap)
			text.Refresh()
		}
	})
	list.HideSeparators = true
	return list
}
