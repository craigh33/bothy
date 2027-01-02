//go:build desktop

package ui

import (
	"slices"
	"sort"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/viewmodel/session"
)

// LogView virtualises display rows while retaining the original records for selection and copy.
type LogView struct {
	Content       *fyne.Container
	List          *widget.List
	Empty         *widget.Label
	Raw, Lines    []string
	SourceRows    []int
	wrap          bool
	fullTimestamp bool
	columns       int
	height        float32
}

// NewLogView builds the shared Workspace, Console and live log viewport.
func NewLogView(selected func(string)) *LogView {
	v := &LogView{Empty: Clipped("")}
	v.Empty.Alignment = fyne.TextAlignCenter
	v.Empty.Hide()
	v.List = v.outputList()
	v.List.OnSelected = func(i int) {
		v.List.UnselectAll()
		if i >= 0 && i < len(v.Lines) {
			if len(v.SourceRows) > i {
				i = v.SourceRows[i]
			}
			selected(v.Raw[i])
		}
	}
	v.Content = container.New(logLayout{layout.NewStackLayout(), v},
		canvas.NewRectangle(Color(ColorNameOutput)), v.List, Line(v.Empty))
	return v
}

// SetLines reflows a snapshot. Copy and selection never use the visual line breaks.
func (v *LogView) SetLines(records []string, wrap bool) {
	if v.wrap == wrap && slices.Equal(v.Raw, records) {
		return
	}
	v.Raw, v.wrap = records, wrap
	v.reflow()
}

func (v *LogView) reflow() {
	format := session.LineFormat{FullTimestamp: v.fullTimestamp}
	if v.wrap {
		format.Columns = v.columns
	}
	v.Lines, v.SourceRows = format.DisplayLines(v.Raw)
	v.List.Refresh()
}

// LogPosition identifies the top record even when a rolling tail drops older entries.
type LogPosition struct {
	record      string
	index, part int
	fraction    float32
	Bottom      bool
}

// Reading returns a position independent of the current wrap width.
func (v *LogView) Reading() LogPosition {
	if len(v.Lines) == 0 || v.height <= 0 {
		return LogPosition{}
	}
	offset := v.List.GetScrollOffset()
	row := min(int(offset/v.height), len(v.Lines)-1)
	pos := LogPosition{index: row, fraction: offset/v.height - float32(row)}
	if len(v.SourceRows) > row {
		pos.index = v.SourceRows[row]
		pos.part = row - sort.SearchInts(v.SourceRows, pos.index)
	}
	pos.record = v.Raw[pos.index]
	pos.Bottom = v.AtEnd()
	return pos
}

// AtEnd accounts for the gap after every row except the last.
func (v *LogView) AtEnd() bool {
	const tolerance = 1
	return v.List.GetScrollOffset()+v.List.Size().Height+tolerance >=
		float32(len(v.Lines))*v.height-v.List.Theme().Size(theme.SizeNamePadding)
}

// Restore follows new output only for a reader at the bottom.
func (v *LogView) Restore(pos LogPosition) {
	if len(v.Lines) == 0 {
		return
	}
	if pos.Bottom {
		v.List.ScrollToBottom()
		return
	}
	index := pos.index
	if pos.record != "" && (index >= len(v.Raw) || v.Raw[index] != pos.record) {
		if match := slices.Index(v.Raw, pos.record); match >= 0 {
			index = match
		}
	}
	index = min(index, len(v.Raw)-1)
	row := index
	if len(v.SourceRows) > 0 {
		row = sort.SearchInts(v.SourceRows, index)
		row = min(row+pos.part, sort.SearchInts(v.SourceRows, index+1)-1)
	}
	v.List.ScrollToOffset((float32(row) + pos.fraction) * v.height)
}

type logLayout struct {
	stack fyne.Layout
	view  *LogView
}

func (l logLayout) MinSize(objects []fyne.CanvasObject) fyne.Size { return l.stack.MinSize(objects) }

func (l logLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	v := l.view
	pos := v.Reading()
	before := v.List.Size()
	l.stack.Layout(objects, size)
	// Leave room for the scroll thumb, the continuation indent and font rounding.
	const indent = 3
	glyph := fyne.MeasureText("M", theme.Size(SizeNameCode), fyne.TextStyle{Monospace: true}).Width
	columns := 0
	if glyph > 0 && size.Width > 0 {
		columns = max(1, int((size.Width-2*theme.InnerPadding()-theme.ScrollBarSize())/glyph)-indent)
	}
	changed := columns != v.columns || v.height == 0
	if changed {
		v.columns = columns
		v.height = v.List.CreateItem().MinSize().Height + v.List.Theme().Size(theme.SizeNamePadding)
		if v.wrap && len(v.Raw) > 0 {
			v.reflow()
		}
	}
	if changed || before != size {
		v.Restore(pos)
	}
}
