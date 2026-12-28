//go:build desktop

package view

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/viewmodel"
	"github.com/craigh33/bothy/internal/proxy"
	"github.com/craigh33/bothy/internal/workspace"
)

func (d *dashboard) tools(id string) {
	m := d.model
	if m.Busy != "" {
		return
	}
	if m.Selection != nil && m.Selection.Changed() {
		dialog.ShowInformation("Unsaved changes", "Apply or discard service changes first.", d.window)
		return
	}
	w := m.Current
	if w.File == "" {
		w.Home = d.client.Home
	}
	catalog := viewmodel.NewCatalog(w, m.Selected)
	for _, tool := range catalog.Items {
		if tool.ID == id {
			d.form(catalog.Target, tool)
			return
		}
	}
	items := catalog.Items
	search := widget.NewEntry()
	search.SetPlaceHolder("Find a tool by name or command…")
	hint := clipped("")
	list := itemList(func() int { return len(items) }, func() (fyne.CanvasObject, func(int)) {
		title, description := clipped(""), clipped("")
		title.TextStyle.Bold = true
		description.SizeName = theme.SizeNameCaptionText
		return container.New(layout.NewCustomPaddedVBoxLayout(-8), title, description), func(i int) {
			t := items[i]
			title.SetText(t.Title + "    ·    " + t.ID)
			description.SetText(t.Group + "    " + t.Description)
		}
	})
	show := dialog.NewCustom("All tools", "Close", container.NewBorder(search, hint, nil, nil, list), d.window)
	list.OnSelected = func(i int) {
		if i < 0 || i >= len(items) {
			return
		}
		show.Hide()
		d.form(catalog.Target, items[i])
	}
	search.OnChanged = func(query string) {
		items = catalog.Search(query)
		list.Refresh()
		list.ScrollToTop()
		hint.SetText(fmt.Sprintf("%d tools    ·    Enter opens the first match", len(items)))
	}
	search.OnSubmitted = func(string) {
		if len(items) > 0 {
			list.Select(0)
		}
	}
	search.OnChanged("")
	const dialogWidth, dialogHeight = 580, 510
	show.Resize(fyne.NewSize(dialogWidth, dialogHeight))
	show.Show()
	d.window.Canvas().Focus(search)
}

func (d *dashboard) form(w workspace.Workspace, t app.Tool) {
	values := map[string]string{}
	if len(t.Fields) == 0 {
		d.prepare(w, t, values, nil)
		return
	}
	info := widget.NewLabel(t.Description)
	info.Wrapping = fyne.TextWrapWord
	fields, runtime := widget.NewForm(), widget.NewForm()
	section := fields
	for _, field := range t.Fields {
		if field.Key == "runtime" {
			section = runtime
		}
		if field.Key == "directory" && w.File == "" {
			field.Default = ""
		}
		label := field.Label
		if field.Required {
			label += " *"
		}
		item := widget.NewFormItem(label, d.field(field, values))
		item.HintText = field.Hint
		section.AppendItem(item)
	}
	var content fyne.CanvasObject = container.NewVScroll(fields)
	if len(runtime.Items) > 0 {
		content = container.NewAppTabs(
			container.NewTabItem("Project", content),
			container.NewTabItem("Runtime & cluster", container.NewVScroll(runtime)),
		)
	}
	title := t.Title
	if w.State.Name != "" && t.ID != app.OpenProject && t.ID != app.Init {
		title += " · " + w.State.String()
	}
	form := dialog.NewCustomWithoutButtons(title, container.NewBorder(info, nil, nil, nil, content), d.window)
	verb := "Run"
	if t.Confirm != "" {
		verb = "Review"
	}
	submit := widget.NewButton(verb, func() { d.prepare(w, t, values, form) })
	submit.Importance = widget.HighImportance
	form.SetButtons([]fyne.CanvasObject{widget.NewButton("Cancel", form.Hide), submit})
	const fieldHeight, maxFormHeight, baseHeight = 70, 560, 210
	const formWidth = 625
	form.Resize(fyne.NewSize(formWidth, min(maxFormHeight, baseHeight+float32(len(t.Fields))*fieldHeight)))
	form.Show()
}

func (d *dashboard) field(f app.Field, values map[string]string) fyne.CanvasObject {
	values[f.Key] = f.Default
	if len(f.Choices) > 0 {
		choices := append([]string{}, f.Choices...)
		if choices[0] == "" {
			choices[0] = "—"
		}
		pick := widget.NewSelect(choices, func(s string) {
			if s == "—" {
				s = ""
			}
			values[f.Key] = s
		})
		pick.SetSelected(cmp.Or(f.Default, choices[0]))
		return pick
	}
	entry := widget.NewEntry()
	entry.SetPlaceHolder(f.Label)
	entry.OnChanged = func(s string) { values[f.Key] = s }
	entry.SetText(f.Default)
	return d.pathInput(f.Key, entry)
}

func (d *dashboard) pathInput(key string, entry *widget.Entry) fyne.CanvasObject {
	if key == "directory" {
		selectFolder := func(folder fyne.ListableURI, err error) {
			if err != nil {
				dialog.ShowError(err, d.window)
				return
			}
			if folder != nil {
				entry.SetText(folder.Path())
			}
		}
		browse := button("", theme.FolderOpenIcon(), func() { dialog.ShowFolderOpen(selectFolder, d.window) })
		return container.NewBorder(nil, nil, nil, browse, entry)
	}
	switch key {
	case "file", "compose", "kubeconfig", "input":
		selectFile := func(reader fyne.URIReadCloser, err error) {
			if err != nil {
				dialog.ShowError(err, d.window)
				return
			}
			if reader == nil {
				return
			}
			entry.SetText(reader.URI().Path())
			if err = reader.Close(); err != nil {
				dialog.ShowError(err, d.window)
			}
		}
		browse := button("", theme.FolderOpenIcon(), func() { dialog.ShowFileOpen(selectFile, d.window) })
		return container.NewBorder(nil, nil, nil, browse, entry)
	}
	return entry
}

func (d *dashboard) prepare(w workspace.Workspace, t app.Tool, values map[string]string, form dialog.Dialog) {
	plan, err := app.Prepare(w, t.ID, values)
	if err != nil {
		dialog.ShowError(err, d.window)
		return
	}
	run := func(confirmed bool) {
		if form != nil {
			form.Hide()
		}
		if t.Interactive {
			d.sessions.openSession(d.ctx, d.client, plan, t, w.State.String())
			return
		}
		d.execute(plan, t, confirmed)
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
		d.window,
	)
	const reviewWidth, reviewHeight = 560, 360
	confirm.Resize(fyne.NewSize(reviewWidth, reviewHeight))
	confirm.Show()
}

func (d *dashboard) execute(plan app.Plan, t app.Tool, confirmed bool) {
	ctx, cancel := context.WithCancel(d.ctx)
	note := widget.NewLabel("Working…")
	note.Wrapping = fyne.TextWrapBreak
	progress := dialog.NewCustomWithoutButtons(t.Title, container.NewVScroll(note), d.window)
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
		result, err := d.client.Run(ctx, plan, opt)
		cancel()
		fyne.Do(func() {
			if d.ctx.Err() != nil {
				return
			}
			progress.Hide()
			d.loadInventory()
			if err != nil {
				d.transcript("Could not complete "+t.Title, strings.TrimSpace(result.Output+"\n"+err.Error()))
				d.model.Refresh()
				return
			}
			if w := result.Opened; w != nil {
				d.model.Open(*w)
				return
			}
			d.model.Refresh()
			if t.ID != app.Proxy {
				d.transcript(t.Title, cmp.Or(result.Output, "Completed."))
			}
		})
	}()
}
