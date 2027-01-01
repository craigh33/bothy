//go:build desktop

package workspace

import (
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"github.com/mattn/go-runewidth"

	"github.com/craigh33/bothy/internal/desktop/view/ui"
)

// Keep the list virtualized with fixed-height rows. Selection and copy use
// original records, including the part beyond the bounded preview.
func (p *detailPanel) wrapLines() {
	char := fyne.MeasureText("M", theme.Size(ui.SizeNameCode), fyne.TextStyle{Monospace: true}).Width
	width := p.list.Size().Width - 2*theme.InnerPadding() - theme.ScrollBarSize()
	if char <= 0 || width <= 0 {
		return
	}
	const minColumns = 8
	columns := max(minColumns, int(width/char))
	p.lines = make([]string, 0, len(p.raw))
	p.sourceRows = make([]int, 0, len(p.raw))
	for i, line := range p.raw {
		if len(line) > ui.LogPreviewBytes {
			line = strings.ToValidUTF8(line[:ui.LogPreviewBytes], "") + "…"
		}
		for part := range strings.SplitSeq(runewidth.Wrap(line, columns), "\n") {
			p.lines = append(p.lines, part)
			p.sourceRows = append(p.sourceRows, i)
		}
	}
}

// Reflow on resize even while polling is paused. Preserve the top record
// when the reader is looking back through wrapped output.
type outputLayout struct {
	stack fyne.Layout
	panel *detailPanel
}

func (l outputLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	return l.stack.MinSize(objects)
}

func (l outputLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	p := l.panel
	before := p.list.Size()
	l.stack.Layout(objects, size)
	if !p.wrap.Checked || !p.wrap.Visible() || len(p.raw) == 0 || before.Width == p.list.Size().Width {
		return
	}
	gap := p.list.Theme().Size(theme.SizeNamePadding)
	height := p.list.CreateItem().MinSize().Height + gap
	offset := p.list.GetScrollOffset()
	end := offset+before.Height >= height*float32(len(p.lines))-gap
	top := min(int(offset/height), len(p.lines)-1)
	if top >= 0 && top < len(p.sourceRows) {
		top = p.sourceRows[top]
	}
	p.wrapLines()
	p.list.Refresh()
	if end {
		p.list.ScrollToBottom()
	} else if len(p.sourceRows) > 0 {
		p.list.ScrollToOffset(float32(sort.SearchInts(p.sourceRows, top)) * height)
	}
}
