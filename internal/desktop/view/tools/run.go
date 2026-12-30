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
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/tools"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/proxy"
)

func (p *Panel) prepare(w workspace.Workspace, t app.Tool, values map[string]string, form dialog.Dialog) {
	plan, err := viewmodel.Prepare(w, t, values)
	var preview string
	if err == nil && t.ID == app.Init {
		preview, err = viewmodel.ProjectPreview(plan)
	}
	if err == nil && t.ID == "reset" {
		err = p.Model.StageDefaults(w.Owner, plan.Value("services"))
		if err == nil {
			form.Hide()
			return
		}
	}
	if err != nil {
		message := err.Error()
		for _, field := range t.Fields {
			if field.Required && strings.TrimSpace(values[field.Key]) == "" {
				message = i18n.T("%s is required", i18n.T(field.Label))
				break
			}
		}
		label := widget.NewLabel(message)
		label.Wrapping = fyne.TextWrapWord
		dialog.ShowCustom(i18n.T("Invalid input"), i18n.T("Close"), label, p.Window)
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
	if preview == "" {
		preview = viewmodel.Review(w, t, plan)
	}
	review := widget.NewLabel(preview)
	review.Wrapping = fyne.TextWrapWord
	confirm := dialog.NewCustomWithoutButtons(i18n.T("Review changes"), container.NewVScroll(review), p.Window)
	submit := widget.NewButton(i18n.T(t.Title), func() { confirm.Hide(); run(true) })
	const reviewWidth, reviewHeight = 560, 360
	cancel := p.showForm(confirm, submit, fyne.NewSize(reviewWidth, reviewHeight))
	p.Window.Canvas().Focus(cancel)
}

func (p *Panel) execute(plan app.Plan, t app.Tool, confirmed bool) {
	ctx, cancel := context.WithCancel(p.Context)
	note := widget.NewLabel(i18n.T("Working…"))
	note.Wrapping = fyne.TextWrapBreak
	progress := dialog.NewCustomWithoutButtons(i18n.T(t.Title), container.NewVScroll(note), p.Window)
	if t.ID == app.Proxy {
		progress.SetButtons([]fyne.CanvasObject{widget.NewButton(i18n.T("Stop proxy"), cancel)})
	}
	const progressWidth, progressHeight = 480, 230
	progress.Resize(ui.DialogSize(p.Window, progressWidth, progressHeight))
	progress.Show()
	opt := app.RunOptions{Confirmed: confirmed, ProxyReady: func(info proxy.Info) {
		fyne.Do(func() {
			if ctx.Err() != nil {
				return
			}
			msg := i18n.T("Serving on %s", info.Address) + "\n" + strings.Join(info.URLs, "\n")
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
				ui.Transcript(p.Window, i18n.T("Could not complete %s", i18n.T(t.Title)), message)
				p.Model.Refresh()
				return
			}
			if w := result.Opened; w != nil {
				p.Model.Open(*w)
				return
			}
			p.Model.Refresh()
			if t.ID != app.Proxy {
				ui.Transcript(p.Window, i18n.T(t.Title), cmp.Or(result.Output, i18n.T("Completed.")))
			}
		})
	}()
}
