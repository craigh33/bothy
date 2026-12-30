package tui

import (
	"context"
	"os"
	"os/signal"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/workspace/proxy"
	"github.com/craigh33/bothy/internal/workspace/status"
)

type toolResult struct {
	intent *sharing.Intent
	result app.Result
	err    error
	proxy  *proxy.Info
}

func (d *dashboardSession) submitTool(ctx context.Context) error {
	p := d.tools
	if p.form.ID == shareTool {
		d.sharePreview(ctx, false)
		return nil
	}
	plan, err := app.Prepare(p.workspace, p.form.ID, p.values)
	if err != nil {
		return err
	}
	p.plan = plan
	p.form.Confirm = plan.Confirmation()
	if p.form.Confirm != "" {
		p.confirm = true
		return nil
	}
	return d.executeTool(ctx)
}

func (d *dashboardSession) executeTool(ctx context.Context) error {
	p := d.tools
	if p.form.ID == shareTool {
		d.sharePreview(ctx, true)
		return nil
	}
	if p.form.Interactive {
		d.tools = nil
		return d.foreground(ctx, p.plan, p.form.Title)
	}
	opts := app.RunOptions{Confirmed: p.confirm}
	p.confirm = false
	p.scroll = 0
	p.running = true
	out := make(chan toolResult, 2)
	d.toolDone = out
	ctx, d.stopTool = context.WithCancel(ctx)
	opts.ProxyReady = func(info proxy.Info) { out <- toolResult{proxy: &info} }
	go func(client app.Client, plan app.Plan) {
		result, err := client.Run(ctx, plan, opts)
		out <- toolResult{result: result, err: err}
	}(d.client, p.plan)
	return nil
}

func (d *dashboardSession) finishTool(r toolResult) {
	p := d.tools
	if info := r.proxy; info != nil {
		p.result = append([]string{info.Address, ""}, info.URLs...)
		if info.Unreadable != nil {
			p.result = append(p.result, "Some workspace records are unreadable. Use ID addresses.")
		}
		return
	}
	d.stopTool()
	d.stopTool = nil
	d.toolDone = nil
	p.running = false
	p.scroll = 0
	if r.intent != nil {
		p.showShare(r.intent)
		return
	}
	p.intent = nil
	if p.catalog == nil {
		d.tools = nil
		d.refresh = true
		d.message = r.result.Output
		if r.err != nil {
			d.actionError = strings.TrimSpace(r.result.Output + "\n" + r.err.Error())
		} else if d.message == "" {
			d.message = p.form.Title + " complete"
		}
		return
	}
	if w := r.result.Opened; w != nil {
		d.w = *w
		d.dashboard = dashboard{
			snapshot: snapshot{state: w.State},
			history:  map[string][]status.Usage{},
			message:  r.result.Output,
		}
		d.refresh = true
		return
	}
	if p.form.ID == app.Proxy && r.err == nil {
		p.form = nil
		p.result = nil
		return
	}
	p.result = []string{}
	if r.result.Output != "" {
		p.result = strings.Split(r.result.Output, "\n")
	}
	if r.err != nil {
		p.resultErr = r.err
		p.result = append(p.result, r.err.Error())
	}
}

func (d *dashboardSession) command(ctx context.Context, key rune, selected string) error {
	id := map[rune]string{'s': app.Shell, 'd': app.Connect, 'b': app.Source, 'p': app.Source, 'u': app.Source, 'r': app.Restart, 'L': app.Follow}[key]
	values := map[string]string{app.Service: selected}
	if key == 'd' &&
		(d.rows[d.index].Source != addonSource || !slices.Contains([]string{"postgres", "mysql", "postgis"}, selected)) {
		d.message = "Select a database add-on first."
		return nil
	}
	if id == app.Source {
		if !slices.Contains(d.state.Projects, selected) {
			d.message = "Select an application first."
			return nil
		}
		values = map[string]string{
			"services": selected,
			app.Mode:   map[rune]string{'b': app.Local, 'p': app.Published, 'u': app.Default}[key],
		}
	}
	// Run rechecks the displayed target against disk before starting the command.
	w := d.w
	w.State = d.state
	plan, err := app.Prepare(w, id, values)
	d.cancelRefresh()
	switch {
	case err != nil:
		d.actionError = err.Error()
		err = nil
	case id == app.Source || id == app.Restart:
		d.tools = &toolsPanel{
			workspace: w,
			target:    w.State.String(),
			plan:      plan,
			form:      &app.Tool{ID: id, Title: selected},
			confirm:   true,
		}
		err = d.executeTool(ctx)
	default:
		err = d.foreground(ctx, plan, selected)
	}
	return err
}

func (d *dashboardSession) foreground(ctx context.Context, plan app.Plan, label string) error {
	if err := d.screen.Suspend(); err != nil {
		return err
	}
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	_, err := d.client.Run(ctx, plan, app.RunOptions{Input: os.Stdin, Output: os.Stdout, Errors: os.Stderr})
	signal.Stop(interrupts)
	d.message = label + " complete"
	if err != nil {
		d.message = err.Error()
	}
	if err = d.screen.Resume(); err != nil {
		return err
	}
	d.screen.EnablePaste()
	d.refresh = true
	return nil
}
