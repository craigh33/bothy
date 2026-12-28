//go:build desktop

package tools

import (
	"cmp"
	"context"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/tools"
	"github.com/craigh33/bothy/internal/proxy"
	"github.com/craigh33/bothy/internal/workspace"
)

func (p *Panel) prepare(w workspace.Workspace, t app.Tool, values map[string]string, form dialog.Dialog) {
	plan, err := viewmodel.Prepare(w, t, values)
	if err != nil {
		dialog.ShowError(err, p.Window)
		return
	}
	run := func(confirmed bool) {
		if form != nil {
			form.Hide()
		}
		if t.Interactive {
			p.Sessions.OpenSession(p.Context, p.Client, plan, t, w.State.String())
			return
		}
		p.execute(plan, t, confirmed)
	}
	if plan.Confirmation() == "" {
		run(false)
		return
	}
	review := widget.NewLabel(viewmodel.Review(w, t, plan))
	review.Wrapping = fyne.TextWrapBreak
	confirm := dialog.NewCustomConfirm(
		"Review changes",
		"Confirm",
		"Cancel",
		container.NewVScroll(review),
		func(ok bool) {
			if ok {
				run(true)
			}
		},
		p.Window,
	)
	const reviewWidth, reviewHeight = 560, 360
	confirm.Resize(fyne.NewSize(reviewWidth, reviewHeight))
	confirm.Show()
}

func (p *Panel) execute(plan app.Plan, t app.Tool, confirmed bool) {
	ctx, cancel := context.WithCancel(p.Context)
	note := widget.NewLabel("Working…")
	note.Wrapping = fyne.TextWrapBreak
	progress := dialog.NewCustomWithoutButtons(t.Title, container.NewVScroll(note), p.Window)
	if t.ID == app.Proxy {
		progress.SetButtons([]fyne.CanvasObject{widget.NewButton("Stop proxy", cancel)})
	}
	const progressWidth, progressHeight = 480, 230
	progress.Resize(fyne.NewSize(progressWidth, progressHeight))
	progress.Show()
	opt := app.RunOptions{Confirmed: confirmed, ProxyReady: func(info proxy.Info) {
		fyne.Do(func() {
			if ctx.Err() != nil {
				return
			}
			msg := "Serving on " + info.Address + "\n" + strings.Join(info.URLs, "\n")
			if info.Unreadable != nil {
				msg += "\n" + info.Unreadable.Error()
			}
			note.SetText(msg)
		})
	}}
	go func() {
		result, err := p.Client.Run(ctx, plan, opt)
		cancel()
		fyne.Do(func() {
			if p.Context.Err() != nil {
				return
			}
			progress.Hide()
			p.Model.RefreshInventory()
			if err != nil {
				message := strings.TrimSpace(result.Output + "\n" + err.Error())
				ui.Transcript(p.Window, "Could not complete "+t.Title, message)
				p.Model.Refresh()
				return
			}
			if w := result.Opened; w != nil {
				p.Model.Open(*w)
				return
			}
			p.Model.Refresh()
			if t.ID != app.Proxy {
				ui.Transcript(p.Window, t.Title, cmp.Or(result.Output, "Completed."))
			}
		})
	}()
}
