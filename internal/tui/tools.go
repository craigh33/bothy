package tui

import (
	"context"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

type toolsPanel struct {
	workspace                workspace.Workspace
	target, query            string
	catalog, items           []app.Tool
	index                    int
	form                     *app.Tool
	values                   map[string]string
	field                    int
	problem                  string
	confirm, running, failed bool
	plan                     app.Plan
	result                   []string
	scroll, page             int
}

func (d *dashboardSession) openTools() {
	if d.editor != nil && d.editor.Changed() {
		d.editor.problem = "Save or cancel service changes first."
		return
	}
	w := workspace.Workspace{Home: d.w.Home}
	target, _ := os.Getwd()
	if !d.picker {
		var err error
		w, err = app.Open(d.w)
		if err != nil {
			d.actionError = err.Error()
			d.actions = nil
			return
		}
		target = w.State.String() + "  ·  " + w.File
		if w.State.Cluster != "" {
			target += "  ·  " + w.State.Cluster
		}
	}
	d.cancelRefresh()
	d.refresh = false
	d.actions = nil
	d.editor = nil
	catalog := app.Tools(w, d.selected())
	d.tools = &toolsPanel{workspace: w, target: target, catalog: catalog, items: catalog}
}

func (d *dashboardSession) handleTools(ctx context.Context, e *tcell.EventKey) error {
	p := d.tools
	p.problem = ""
	switch {
	case d.pasting:
		if p.form != nil && !p.confirm && !p.running && p.result == nil && e.Key() == tcell.KeyRune {
			p.edit(e)
		}
	case p.running:
		if e.Key() == tcell.KeyEscape && p.form.ID == app.Proxy {
			d.stopTool()
		}
		if e.Rune() == 'q' && p.form.ID == app.Proxy {
			d.quit = true
		}
		p.scrollPage(e)
	case p.result != nil:
		if e.Key() == tcell.KeyEscape {
			p.form = nil
			p.result = nil
			p.failed = false
			p.scroll = 0
		}
		p.scrollPage(e)
	case p.confirm:
		switch {
		case e.Key() == tcell.KeyEscape:
			p.confirm = false
			p.scroll = 0
			if len(p.form.Fields) == 0 {
				p.form = nil
			}
		case e.Rune() == 'y':
			return d.executeTool(ctx)
		default:
			p.scrollPage(e)
		}
	case p.form == nil:
		if e.Key() == tcell.KeyEscape {
			d.tools = nil
			d.refresh = true
		} else if p.search(e) {
			return d.submitTool(ctx)
		}
	case e.Key() == tcell.KeyEscape:
		p.form = nil
	case e.Key() == tcell.KeyEnter:
		return d.submitTool(ctx)
	default:
		p.edit(e)
	}
	return nil
}

func (p *toolsPanel) search(e *tcell.EventKey) bool {
	switch key := e.Key(); {
	case key == tcell.KeyUp && len(p.items) > 0:
		p.index = max(0, p.index-1)
	case key == tcell.KeyDown:
		p.index = max(0, min(len(p.items)-1, p.index+1))
	case key == tcell.KeyEnter:
		if len(p.items) == 0 {
			return false
		}
		tool := p.items[p.index]
		p.form = &tool
		p.field, p.scroll = 0, 0
		p.values = map[string]string{}
		for _, f := range tool.Fields {
			p.values[f.Key] = f.Default
			if f.Default == "" && len(f.Choices) != 0 {
				p.values[f.Key] = f.Choices[0]
			}
		}
		return len(tool.Fields) == 0
	default:
		p.query = editText(e, p.query)
		p.filter()
	}
	return false
}

func (p *toolsPanel) filter() {
	p.index = 0
	query := strings.ToLower(strings.TrimSpace(p.query))
	switch query {
	case "ports --repair":
		query = "repair"
	case "services --reset":
		query = "reset"
	}
	p.items = nil
	for _, tool := range p.catalog {
		group := strings.ToLower(tool.Group)
		label := group + " " + strings.ToLower(tool.Title) + " " + tool.ID
		id := tool.ID
		if group == "database" {
			id = "db " + tool.ID
			label += " " + id
		}
		if tool.ID == query || id == query {
			p.items = append([]app.Tool{tool}, p.items...)
		} else if strings.Contains(label, query) {
			p.items = append(p.items, tool)
		}
	}
}

func (p *toolsPanel) edit(e *tcell.EventKey) {
	n := len(p.form.Fields)
	if n == 0 {
		return
	}
	f := p.form.Fields[p.field]
	switch key := e.Key(); {
	case key == tcell.KeyUp || key == tcell.KeyBacktab:
		p.field = (p.field + n - 1) % n
	case key == tcell.KeyDown || key == tcell.KeyTab:
		p.field = (p.field + 1) % n
	case (key == tcell.KeyLeft || key == tcell.KeyRight) && len(f.Choices) > 0:
		i := slices.Index(f.Choices, p.values[f.Key])
		step := 1
		if e.Key() == tcell.KeyLeft {
			step = -1
		}
		p.values[f.Key] = f.Choices[(i+step+len(f.Choices))%len(f.Choices)]
	default:
		if len(f.Choices) == 0 {
			p.values[f.Key] = editText(e, p.values[f.Key])
		}
	}
}

func editText(e *tcell.EventKey, text string) string {
	const maxInput = 4096
	switch key := e.Key(); {
	case key == tcell.KeyCtrlU:
		return ""
	case key == tcell.KeyBackspace || key == tcell.KeyBackspace2:
		if chars := []rune(text); len(chars) > 0 {
			return string(chars[:len(chars)-1])
		}
	case key == tcell.KeyRune && len(text) < maxInput && unicode.IsPrint(e.Rune()):
		return text + string(e.Rune())
	}
	return text
}

func (p *toolsPanel) scrollPage(e *tcell.EventKey) {
	const last = 1 << 20
	page := max(1, p.page-1)
	switch key := e.Key(); {
	case key == tcell.KeyUp && p.scroll > 0:
		p.scroll = max(0, p.scroll-1)
	case key == tcell.KeyDown:
		p.scroll++
	case key == tcell.KeyPgUp:
		p.scroll = max(0, p.scroll-page)
	case key == tcell.KeyPgDn:
		p.scroll += page
	case key == tcell.KeyHome:
		p.scroll = 0
	case key == tcell.KeyEnd:
		p.scroll = last
	}
}
