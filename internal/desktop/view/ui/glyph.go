//go:build desktop

package ui

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

const (
	FolderIcon = "folder"
	SearchIcon = "search"
	CopyIcon   = "copy"
	OpenIcon   = "open"
)

// Glyph draws the same line icons on light and dark surfaces.
type Glyph struct {
	Symbol string
	Tone   fyne.ThemeColorName
}

func (g Glyph) Name() string { return "bothy-" + g.Symbol + "-" + string(g.Tone) + ".svg" }

func (g Glyph) Content() []byte {
	role := g.Tone
	if role == "" {
		role = theme.ColorNamePlaceHolder
	}
	c, _ := color.NRGBAModel.Convert(theme.Color(role)).(color.NRGBA)
	width := "1.65"
	if g.Symbol == "more" {
		width = "3.8"
	}
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="-1 -1 26 26"><path fill="none" stroke="#%02x%02x%02x" stroke-width="%s" stroke-linecap="round" stroke-linejoin="round" d="%s"/></svg>`
	return fmt.Appendf(nil, svg, c.R, c.G, c.B, width, g.path())
}

func (g Glyph) path() string {
	switch g.Symbol {
	case "workspace":
		return "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z"
	case FolderIcon:
		return "M3 19V5a1 1 0 0 1 1-1h6l2 3h8a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1ZM3 10h18"
	case "console":
		return "m4 6 6 6-6 6m9-1h7"
	case "search":
		return "M16.5 16.5 21 21 M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0"
	case "settings":
		return "M4 6h3m4 0h9M4 12h9m4 0h3M4 18h4m4 0h8M11 6a2 2 0 1 0-4 0 2 2 0 1 0 4 0M17 12a2 2 0 1 0-4 0 2 2 0 1 0 4 0M12 18a2 2 0 1 0-4 0 2 2 0 1 0 4 0"
	case "help":
		return "M21.5 12a9.5 9.5 0 1 1-19 0 9.5 9.5 0 1 1 19 0M9 9a3 3 0 1 1 5 2.3l-2 1.5v1M12 17h.05"
	case "down":
		return "m6 9 6 6 6-6"
	case "check":
		return "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0m-13 0 3 3 5-6"
	case "minus":
		return "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M8 12h8"
	case "play":
		return "M6 4v16l13-8z"
	case "pause":
		return "M8 5v14M16 5v14"
	case "stop":
		return "M7 4.5h10a2.5 2.5 0 0 1 2.5 2.5v10a2.5 2.5 0 0 1-2.5 2.5H7A2.5 2.5 0 0 1 4.5 17V7A2.5 2.5 0 0 1 7 4.5z"
	case "more":
		return "M5 12h.1M12 12h.1M19 12h.1"
	case "cluster":
		return "M2 4h20v13H2zM8 21h8m-4-4v4"
	case "watch":
		return "M2 12c5-10 15-10 20 0-5 10-15 10-20 0M15.3 12a3.3 3.3 0 1 1-6.6 0 3.3 3.3 0 1 1 6.6 0"
	case "copy":
		return "M9 9h12v12H9zM15 6V3H3v12h3"
	case "open":
		return "M10 5H4v15h15v-6m-9 0L21 3m-8 0h8v8"
	case "refresh":
		return "M20 10a8 8 0 1 0-1 7m1-13v6h-6"
	case "warning":
		return "m12 3-10 17h20ZM12 9v5m0 3h.01"
	case "metrics":
		return "M2 13h5l3-9 4 16 3-10 2 3h3"
	case "x":
		return "m6 6 12 12M6 18 18 6"
	case "expand":
		return "M3 9V3h6m6 0h6v6m0 6v6h-6m-6 0H3v-6"
	}
	return g.servicePath()
}

func (g Glyph) servicePath() string {
	switch g.Symbol {
	case "api":
		return "M12 2 3 7v10l9 5 9-5V7Zm0 20V12l9-5M3 7l9 5M7.5 4.5l9 5v3"
	case "web":
		return "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M3 12h18M12 3c-5 4-5 14 0 18 5-4 5-14 0-18Z"
	case "worker":
		return "M12 3 2 8l10 5 10-5Zm-10 9 10 5 10-5M2 16l10 5 10-5"
	case "clock":
		return "M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 6v6l4 2"
	case "db":
		return "M4 6c0-5 16-5 16 0s-16 5-16 0v12c0 5 16 5 16 0V6m0 6c0 5-16 5-16 0"
	case "bolt":
		return "M14 2 4 14h7l-1 8 10-13h-7Z"
	}
	return ""
}
