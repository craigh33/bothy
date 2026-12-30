package tui

import (
	"os"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

const (
	wideScreen = 75
	minColumns = 44
	minRows    = 12
	fullRows   = 17
)

func tooSmall(width, height int) bool { return width < minColumns || height < minRows }

type frame struct {
	*dashboard

	screen                                             tcell.Screen
	width, height                                      int
	base, accent, good, warn, dim, focus, edge, active tcell.Style
}

func (d *frame) palette() {
	base := tcell.StyleDefault
	if _, plain := os.LookupEnv("NO_COLOR"); plain || d.screen.Colors() == 0 {
		d.base, d.dim, d.edge = base, base.Dim(true), base
		d.accent, d.warn, d.good = base.Bold(true), base.Bold(true), base
		d.focus = base.Reverse(true).Bold(true)
		d.active = d.focus
		return
	}
	const (
		night = 0x0d1923
		snow  = 0xe1eaf1
		moss  = 0x6ce0bd
		water = 0x66d6f3
		fire  = 0xffbc6e
		mist  = 0xa2b9cb
		stone = 0x54778b
		inlet = 0x193b48
	)
	d.base = base.Background(tcell.NewHexColor(night)).Foreground(tcell.NewHexColor(snow))
	d.good = d.base.Foreground(tcell.NewHexColor(moss))
	d.accent = d.base.Foreground(tcell.NewHexColor(water)).Bold(true)
	d.warn = d.base.Foreground(tcell.NewHexColor(fire)).Bold(true)
	d.dim = d.base.Foreground(tcell.NewHexColor(mist))
	d.edge = d.base.Foreground(tcell.NewHexColor(stone))
	d.focus = d.base.Foreground(tcell.NewHexColor(inlet)).Background(tcell.NewHexColor(snow)).Reverse(true).Bold(true)
	d.active = d.good.Reverse(true).Bold(true)
}

// Write cells, never terminal escape sequences from pod logs or events.
func (d *frame) printAt(x, y int, style tcell.Style, text string) {
	for _, ch := range text {
		if !unicode.IsPrint(ch) {
			ch = ' '
		}
		n := runewidth.RuneWidth(ch)
		if n < 1 {
			continue
		}
		if x+n > d.width {
			return
		}
		d.screen.SetContent(x, y, ch, nil, style)
		x += n
	}
}

func middle(text string, width int) string {
	if runewidth.StringWidth(text) <= width {
		return text
	}
	left := runewidth.Truncate(text, width/2, "")
	return left + runewidth.TruncatePrefix(text, width-runewidth.StringWidth(left), "…")
}

func (d *frame) row(x, y, width int, selected bool, text string) {
	mark, style := "  ", d.base
	if selected {
		mark, style = "› ", d.focus
	}
	d.printAt(x, y, style, runewidth.FillRight(mark+runewidth.Truncate(text, width-2, "…"), width))
}

func (d *frame) box(x, y, width, height int, title, note string) {
	bottom := y + height - 1
	rule := strings.Repeat("─", width-2)
	d.printAt(x, y, d.edge, "╭"+rule+"╮")
	for i := y + 1; i < bottom; i++ {
		d.printAt(x, i, d.edge, "│")
		d.printAt(x+width-1, i, d.edge, "│")
	}
	d.printAt(x, bottom, d.edge, "╰"+rule+"╯")
	const margins = 6
	d.printAt(x+2, y, d.accent, " "+middle(title, width-margins)+" ")
	n := runewidth.StringWidth(note)
	if n > 0 && runewidth.StringWidth(title)+n+10 < width {
		d.printAt(x+width-n-3, y, d.dim, " "+note+" ")
	}
}

// Each hint is a whole key and label so narrow terminals never show a partial shortcut.
func (d *frame) keys(x, y int, hints ...string) {
	for _, hint := range hints {
		size := runewidth.StringWidth(hint)
		if x+size > d.width-1 {
			continue
		}
		key, label, _ := strings.Cut(hint, " ")
		d.printAt(x, y, d.warn, key)
		d.printAt(x+runewidth.StringWidth(key)+1, y, d.dim, label)
		x += size + 2
	}
}
