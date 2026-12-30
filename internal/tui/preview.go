package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/project/config"
)

type previewReview struct {
	file, project string
	link          config.Preview
}

func (d *dashboardSession) reviewPreview(project string) {
	if project == "" {
		return
	}
	p, err := sharing.Read(d.w.File, project)
	if err != nil {
		d.message = err.Error()
		return
	}
	now := time.Now()
	if !sharing.ActionsFor(p, now).Open {
		d.message = "This team preview has expired."
		return
	}
	d.cancelRefresh()
	d.refresh = false
	d.tools = &toolsPanel{
		preview: &previewReview{file: d.w.File, project: project, link: p},
		target:  project + " · " + d.w.File, confirm: true,
		form: &app.Tool{
			Title: "Open team preview", Description: "Opening in your browser…",
			Confirm: strings.Join(sharing.Lines(p, now, fmt.Sprintf), "\n"),
		},
	}
}

func (d *dashboardSession) confirmPreview(ctx context.Context, e *tcell.EventKey) {
	p := d.tools
	switch {
	case e.Key() == tcell.KeyEscape:
		d.tools = nil
		d.refresh = true
	case e.Rune() == 'y':
		review := *p.preview
		p.running, p.confirm = true, false
		ctx, d.stopTool = context.WithCancel(ctx)
		done := make(chan toolResult, 1)
		d.toolDone = done
		go func() {
			done <- toolResult{err: sharing.Open(ctx, review.file, review.project, review.link)}
		}()
	default:
		p.scrollPage(e)
	}
}
