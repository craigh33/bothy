package tui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/project/config"
)

const shareTool = "preview --share"

func (d *dashboardSession) addShareTool(catalog []app.Tool) []app.Tool {
	if d.picker || !d.broker.Enabled() {
		return catalog
	}
	cfg, err := config.Read(d.w.File, false)
	if err != nil || len(cfg.Projects) == 0 {
		return catalog
	}
	names := slices.Sorted(maps.Keys(cfg.Projects))
	selected := d.selected()
	if !slices.Contains(names, selected) {
		selected = names[0]
	}
	return append(catalog, app.Tool{
		ID:          shareTool,
		Group:       "Workspace",
		Title:       "Share preview",
		Confirm:     "Review the platform offer.",
		Description: "Request access details from the platform before sharing.",
		Fields: []app.Field{
			{Key: app.Service, Label: "Service", Default: selected, Choices: names, Required: true},
		},
	})
}

// An explicit form submission only asks for the policy. The second step
// consumes that exact review after the user confirms it.
func (d *dashboardSession) sharePreview(ctx context.Context, confirmed bool) {
	p := d.tools
	service, file := p.values[app.Service], p.workspace.File
	intent, broker := p.intent, d.broker
	p.confirm, p.running, p.scroll = false, true, 0
	done := make(chan toolResult, 1)
	d.toolDone = done
	ctx, d.stopTool = context.WithCancel(ctx)
	go func() {
		if !confirmed {
			review, err := broker.Request(ctx, file, service)
			done <- toolResult{intent: review, err: err}
			return
		}
		address, err := intent.Confirm(ctx, true)
		var output string
		if err == nil {
			output = "Published " + address
		}
		done <- toolResult{result: app.Result{Output: output}, err: err}
	}()
}

func (p *toolsPanel) showShare(intent *sharing.Intent) {
	p.intent = intent
	p.confirm = true
	p.form.Confirm = strings.Join(intent.Lines(fmt.Sprintf), "\n")
}
