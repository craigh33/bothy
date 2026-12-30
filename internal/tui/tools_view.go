package tui

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/mattn/go-runewidth"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
)

const (
	firstToolRow   = 4
	toolFooterRows = 3
	toolColumnGap  = 4 // Selection marker and space between columns.
	toolTarget     = "Target  "
)

func (d *frame) drawTools() {
	p := d.tools
	width := d.width - 2
	title := "Command palette"
	if p.form != nil {
		title = p.form.Title
	}
	badge, style := "", d.dim
	switch {
	case p.form == nil:
		if len(p.items) > 0 {
			badge = fmt.Sprintf("%d/%d", p.index+1, len(p.items))
		}
	case p.running:
		badge, style = "Running…", d.accent
		if p.form.ID == app.Proxy && p.result != nil {
			badge, style = "Proxy running", d.good
		}
	case p.result != nil:
		badge, style = "Success", d.good
		switch {
		case errors.Is(p.resultErr, sharing.ErrPending):
			badge, style = "Pending", d.warn
		case errors.Is(p.resultErr, sharing.ErrUnknown):
			badge, style = "Unknown", d.warn
		case p.resultErr != nil:
			badge, style = "Failed", d.warn
		}
	case p.confirm:
		badge, style = "Confirm", d.warn
	case len(p.form.Fields) > 0:
		badge = fmt.Sprintf("%d/%d", p.field+1, len(p.form.Fields))
	}
	space := width - runewidth.StringWidth(badge)
	d.printAt(1, 0, d.accent, runewidth.Truncate("BOTHY / "+title, space-1, "…"))
	d.printAt(space+1, 0, style, badge)
	// A long config path sits between the workspace name and the cluster.
	target, room := p.target, width-len(toolTarget)
	if runewidth.StringWidth(target) > room {
		left := runewidth.Truncate(target, room/2, "")
		target = left + runewidth.TruncatePrefix(target, room-runewidth.StringWidth(left), "…")
	}
	d.printAt(1, 1, d.dim, toolTarget+target)
	switch {
	case p.form == nil:
		d.drawToolPalette()
	case p.running || p.result != nil || p.confirm:
		d.drawToolPage()
	default:
		d.drawToolForm()
	}
}

func (d *frame) drawToolPalette() {
	p := d.tools
	const search = "Search  "
	width := d.width - 2
	d.printAt(1, 2, d.base, search+runewidth.TruncatePrefix(p.query+"▏", width-len(search), "…"))
	keys := "↑↓ select   Enter open   Esc back"
	if d.width >= wideScreen {
		keys = "Type to filter   ↑↓ select   Enter open   Esc back"
	}
	d.printAt(1, d.height-1, d.accent, keys)
	if len(p.items) == 0 {
		d.printAt(1, firstToolRow, d.warn, "No matching commands.")
		d.drawToolHint("Use Backspace to shorten your search.")
		return
	}

	const maxTitle, maxGroup = 32, 12
	titleWidth := min(maxTitle, width-maxGroup-toolColumnGap)
	groupWidth := width - titleWidth - toolColumnGap
	if d.width >= wideScreen {
		groupWidth = maxGroup
		d.printAt(7+titleWidth+groupWidth, firstToolRow-1, d.dim, "DESCRIPTION")
	}
	d.printAt(3, firstToolRow-1, d.dim, "COMMAND")
	d.printAt(5+titleWidth, firstToolRow-1, d.dim, "GROUP")
	room := d.height - firstToolRow - toolFooterRows
	start := max(0, min(p.index-room/2, len(p.items)-room))
	for i := start; i < min(len(p.items), start+room); i++ {
		item := p.items[i]
		mark, style := "  ", d.base
		if i == p.index {
			mark, style = "› ", d.focus
		}
		title := runewidth.FillRight(runewidth.Truncate(item.Title, titleWidth, "…"), titleWidth)
		line := mark + title + "  " + runewidth.Truncate(item.Group, groupWidth, "…")
		if d.width >= wideScreen {
			line = runewidth.FillRight(line, titleWidth+groupWidth+toolColumnGap) + "  " + item.Description
		}
		d.printAt(1, firstToolRow+i-start, style, runewidth.FillRight(runewidth.Truncate(line, width, "…"), width))
	}
	d.drawToolHint(p.items[p.index].Description)
}

func (d *frame) drawToolForm() {
	p := d.tools
	width := d.width - 2
	submit := "Enter run"
	if p.form.Confirm != "" {
		submit = "Enter review"
	}
	d.printAt(1, 2, d.dim, runewidth.Truncate(p.form.Description, width, "…"))
	if len(p.form.Fields) == 0 {
		d.drawToolHint("")
		d.printAt(1, d.height-1, d.accent, submit+"   Esc back")
		return
	}
	const maxLabel = 24
	labelWidth := min(maxLabel, width*2/5)
	d.printAt(3, firstToolRow-1, d.dim, "FIELD")
	d.printAt(5+labelWidth, firstToolRow-1, d.dim, "VALUE")
	room := d.height - firstToolRow - toolFooterRows
	start := max(0, min(p.field-room/2, len(p.form.Fields)-room))
	for i := start; i < min(len(p.form.Fields), start+room); i++ {
		d.drawToolField(i, firstToolRow+i-start, labelWidth)
	}
	active := p.form.Fields[p.field]
	hint := active.Hint
	if active.Required {
		hint = "* Required  " + hint
	}
	d.drawToolHint(hint)
	keys := "↑↓  Ctrl-U clear"
	if len(active.Choices) > 0 {
		keys = "↑↓ field  ←→ pick"
	}
	if d.width >= wideScreen {
		keys = "↑↓ Tab field  ←→ choose  Ctrl-U clear"
	}
	const fullHelpWidth = 96
	if d.width >= fullHelpWidth {
		keys = "↑↓ Tab/Shift-Tab field  ←→ choose  Backspace delete  Ctrl-U clear"
	}
	d.printAt(1, d.height-1, d.accent, keys+"  "+submit+"  Esc back")
}

func (d *frame) drawToolField(i, y, labelWidth int) {
	p := d.tools
	field := p.form.Fields[i]
	suffix := ""
	if field.Required {
		suffix = " *"
	}
	label := runewidth.Truncate(field.Label, labelWidth-len(suffix), "…") + suffix
	value := p.values[field.Key]
	width := d.width - 2
	valueWidth := width - labelWidth - toolColumnGap
	mark, style := "  ", d.base
	if value == "" && (i != p.field || len(field.Choices) > 0) {
		value = "—"
	}
	if i == p.field {
		mark, style = "› ", d.focus
		if len(field.Choices) > 0 {
			const arrows = 4
			value = "‹ " + runewidth.Truncate(value, valueWidth-arrows, "…") + " ›"
		} else {
			value = runewidth.TruncatePrefix(value+"▏", valueWidth, "…")
		}
	}
	line := mark + runewidth.FillRight(label, labelWidth) + "  " + runewidth.Truncate(value, valueWidth, "…")
	d.printAt(1, y, style, runewidth.FillRight(line, width))
}

func (d *frame) drawToolHint(text string) {
	style := d.dim
	if d.tools.problem != "" {
		text, style = d.tools.problem, d.warn
	}
	width := d.width - 2
	first, rest, _ := strings.Cut(runewidth.Wrap(text, width), "\n")
	d.printAt(1, d.height-toolFooterRows, style, first)
	d.printAt(1, d.height-2, style, runewidth.Truncate(rest, width, "…"))
}

func (d *frame) drawToolPage() {
	p := d.tools
	const firstLine = 3
	top := firstLine
	keys := "↑↓ PgUp/Dn Home End scroll   Esc back"
	text := p.result
	switch {
	case p.running:
		keys = "Ctrl-C quit"
		if p.form.ID == app.Proxy {
			keys = "↑↓ scroll   Esc stop proxy"
		}
		if len(text) == 0 {
			text = []string{p.form.Description}
		}
	case p.confirm && p.intent != nil:
		keys = "↑↓ scroll   y publish   Esc cancel"
		text = strings.Split(p.form.Confirm, "\n")
	case p.confirm && p.result == nil:
		keys = "↑↓ scroll   y confirm   Esc edit"
		if p.preview != nil {
			keys = "↑↓ scroll   y open   Esc cancel"
		}
		// Keep the warning visible while reviewing a long path or list of options.
		warning := strings.Split(runewidth.Wrap(p.form.Confirm, d.width-2), "\n")
		shown := min(len(warning), d.height-top-toolFooterRows)
		for _, line := range warning[:shown] {
			d.printAt(1, top, d.warn, line)
			top++
		}
		text = warning[shown:]
		if diff := p.plan.SettingsDiff(fmt.Sprintf); diff != "" {
			text = append(text, strings.Split(diff, "\n")...)
		}
		if runewidth.StringWidth(p.target) > d.width-2-len(toolTarget) {
			text = append(text, toolTarget+p.target)
		}
		for _, field := range p.form.Fields {
			value := p.plan.Value(field.Key)
			if value != "" {
				text = append(text, field.Label+"  "+value)
			}
		}
	case len(text) == 0:
		text = []string{"No output."}
	}
	d.drawToolLines(top, text)
	d.printAt(1, d.height-1, d.accent, keys)
}

func (d *frame) drawToolLines(top int, text []string) {
	p := d.tools
	width := d.width - 2
	rows := make([]string, 0, len(text))
	for _, line := range text {
		line = strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) && r != '\n' {
				return ' '
			}
			return r
		}, line)
		rows = append(rows, strings.Split(runewidth.Wrap(line, width), "\n")...)
	}
	room := d.height - top - 2
	p.page = room
	p.scroll = max(0, min(p.scroll, len(rows)-room))
	end := min(len(rows), p.scroll+room)
	for i, line := range rows[p.scroll:end] {
		d.printAt(1, top+i, d.base, line)
	}
	if len(rows) > room {
		d.printAt(1, d.height-2, d.dim, fmt.Sprintf("Lines %d–%d of %d", p.scroll+1, end, len(rows)))
	}
}
