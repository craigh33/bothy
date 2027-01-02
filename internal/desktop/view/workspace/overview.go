//go:build desktop

package workspace

import (
	"cmp"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

type overviewLayout struct{ split bool }

func (l *overviewLayout) MinSize(items []fyne.CanvasObject) fyne.Size {
	a, b := items[0].MinSize().Height, items[1].MinSize().Height
	if l.split {
		return fyne.NewSize(0, max(a, b))
	}
	return fyne.NewSize(0, a+b+ui.Gap)
}
func (l *overviewLayout) Layout(items []fyne.CanvasObject, size fyne.Size) {
	const splitUnits = 48
	a, b := items[0], items[1]
	l.split = size.Width >= theme.TextSize()*splitUnits
	if l.split {
		width := (size.Width - ui.Inset) / 2
		a.Move(fyne.NewPos(0, 0))
		a.Resize(fyne.NewSize(width, a.MinSize().Height))
		b.Move(fyne.NewPos(width+ui.Inset, 0))
		b.Resize(fyne.NewSize(width, b.MinSize().Height))
		return
	}
	a.Move(fyne.NewPos(0, 0))
	a.Resize(fyne.NewSize(size.Width, a.MinSize().Height))
	b.Move(fyne.NewPos(0, a.Size().Height+ui.Gap))
	b.Resize(fyne.NewSize(size.Width, b.MinSize().Height))
}

func valueRow(label, value string) fyne.CanvasObject {
	caption := ui.Clipped(label)
	caption.SizeName = theme.SizeNameCaptionText
	caption.Importance = widget.LowImportance
	field := ui.Clipped(value)
	field.TextStyle.Monospace = true
	field.SizeName = ui.SizeNameCode
	field.Selectable = true
	copyValue := ui.Button(
		"",
		ui.Glyph{Symbol: ui.CopyIcon},
		func() { fyne.CurrentApp().Clipboard().SetContent(value) },
	)
	if label == "" {
		field.Importance = widget.HighImportance
		field.TextStyle.Bold = true
		return container.NewBorder(nil, nil, nil, copyValue, ui.Line(field))
	}
	const captionUnits = 6
	return container.NewBorder(
		nil,
		nil,
		container.NewGridWrap(fyne.NewSize(captionUnits*theme.TextSize(), caption.MinSize().Height), caption),
		copyValue,
		ui.Line(field),
	)
}

func (d *dashboard) overviewContent(info viewmodel.Overview) fyne.CanvasObject {
	m := d.model
	if m.Selected == "" {
		return widget.NewLabel(i18n.T("Select a service"))
	}
	facts := container.NewGridWithColumns(3)
	next := viewmodel.Field{Label: i18n.T("Next start"), Value: info.Next}
	if info.Next == "" {
		next = viewmodel.Field{Label: i18n.T("Replicas"), Value: info.Ready}
	}
	if m.Selection != nil && m.Selection.Watching() && info.Next != "" {
		next.Label = i18n.T("On save")
	}
	for _, item := range []viewmodel.Field{
		{Label: i18n.T("Source"), Value: info.Source}, {Label: i18n.T("Restarts"), Value: info.Restarts}, next,
	} {
		title := ui.Clipped(item.Label)
		title.SizeName = theme.SizeNameCaptionText
		title.Importance = widget.LowImportance
		value := ui.Clipped(cmp.Or(item.Value, "—"))
		value.TextStyle.Bold = true
		facts.Add(container.NewVBox(title, value))
	}
	head := widget.NewLabel(info.State)
	head.TextStyle.Bold = true
	if info.State == i18n.T("Ready") {
		head.Importance = widget.SuccessImportance
	}
	if info.State == i18n.T("PortOffline") {
		head.Importance = widget.WarningImportance
	}
	left := container.NewVBox(head, facts)
	address := cmp.Or(info.Address, info.Endpoint)
	if address != "" {
		endpoint := valueRow("", address)
		if info.Address != "" && !d.paused {
			open := ui.Button("", ui.Glyph{Symbol: ui.OpenIcon}, func() { d.browse(info.Address) })
			endpoint = container.NewBorder(nil, nil, nil, open, endpoint)
		}
		left.Objects[0] = outlined(container.NewBorder(nil, nil, ui.Line(head), nil, endpoint))
	}
	show := ui.Button(i18n.T("Deployment details"), theme.InfoIcon(), d.deploymentDetails)
	show.Alignment = widget.ButtonAlignLeading
	if len(info.Notes)+len(info.Metadata) > 0 {
		left.Add(widget.NewSeparator())
		left.Add(show)
	}
	right := container.NewVBox()
	for _, f := range info.Metadata {
		if f.Value == address || f.Label == i18n.T("Phase") || f.Label == i18n.T("Context") {
			continue
		}
		right.Add(valueRow(f.Label, f.Value))
		if len(right.Objects) == 3 {
			break
		}
	}
	if info.Image != "" {
		right.Add(valueRow(i18n.T("Image"), info.Image))
	}
	return container.New(&overviewLayout{}, left, right)
}

func (d *dashboard) deploymentDetails() {
	m := d.model
	info := m.Describe()
	full := viewmodel.Details(m.Snapshot, m.Selected, app.Overview, "")
	metadata := container.New(layout.NewFormLayout())
	fields := container.NewVBox(metadata)
	for _, f := range info.Metadata {
		value := widget.NewLabelWithStyle(f.Value, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
		value.Wrapping = fyne.TextWrapBreak
		value.SizeName = ui.SizeNameCode
		value.Selectable = true
		title := widget.NewLabel(f.Label)
		title.Importance = widget.LowImportance
		cp := ui.Button("", ui.Glyph{Symbol: ui.CopyIcon}, func() { fyne.CurrentApp().Clipboard().SetContent(f.Value) })
		metadata.Add(title)
		metadata.Add(container.NewBorder(nil, nil, nil, cp, value))
	}
	for _, line := range info.Notes {
		l := widget.NewLabel(line)
		l.Wrapping = fyne.TextWrapWord
		l.Selectable = true
		fields.Add(l)
	}
	copyAll := ui.Button(
		i18n.T("Copy output"),
		ui.Glyph{Symbol: ui.CopyIcon},
		func() { fyne.CurrentApp().Clipboard().SetContent(strings.Join(full, "\n")) },
	)
	show := ui.NewDialog(m.Selected+" · "+i18n.T("Deployment details"), container.NewVScroll(fields), d.window)
	const width, height = 720, 480
	show.SetActions(ui.DialogSize(d.window, width, height), copyAll, ui.Button(i18n.T("Close"), nil, show.Hide))
	show.Show()
}
