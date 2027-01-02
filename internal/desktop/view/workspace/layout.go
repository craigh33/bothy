//go:build desktop

package workspace

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

// panelLayout keeps the table and inspector independently scrollable.
// Only a single copy of the plots exists as they change position between pages.
type panelLayout struct {
	table                      *widget.List
	model                      *viewmodel.Workspace
	switcher                   *widget.Button
	detail, expanded, measured bool
}

func (l *panelLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	minSize := objects[0].MinSize().Max(objects[2].MinSize())
	const visibleRows = 8
	minSize.Height = min(minSize.Height, visibleRows*theme.TextSize())
	minSize.Height += l.switcher.MinSize().Height + ui.Gap
	return minSize
}

func (l *panelLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	services, console, inspector, charts := objects[0], objects[1], objects[2], objects[3]
	if l.model.Page == viewmodel.ConsolePage {
		services.Hide()
		l.console(console, inspector, charts, size)
		return
	}
	console.Hide()
	const minRows = 4
	minTable := services.MinSize().Height + float32(minRows-1)*theme.TextSize()
	minOutput := inspector.MinSize().Height + theme.TextSize()
	if size.Height < minTable+minOutput+ui.Inset ||
		size.Width < max(services.MinSize().Width, inspector.MinSize().Width) {
		charts.Hide()
		l.single(services, inspector, size)
		return
	}
	l.switcher.Hide()
	services.Show()
	inspector.Show()
	const tableShare = 0.56
	rowHeight := columns{}.MinSize(nil).Height + theme.Padding()
	contentHeight := services.MinSize().Height + rowHeight*float32(max(0, l.table.Length()-1)) + ui.Tight
	height := min(max(minTable, size.Height*tableShare), size.Height-minOutput-ui.Inset, contentHeight)
	services.Move(fyne.NewPos(0, 0))
	services.Resize(fyne.NewSize(size.Width, height))
	y := height + ui.Inset
	width := size.Width
	const plotUnits = 21
	plotWidth := plotUnits * theme.TextSize()
	if l.measured && size.Height-y >= charts.MinSize().Height &&
		width-plotWidth-ui.Inset >= inspector.MinSize().Width {
		width -= plotWidth + ui.Inset
		charts.Move(fyne.NewPos(width+ui.Inset, y))
		charts.Resize(fyne.NewSize(plotWidth, size.Height-y))
		charts.Show()
	} else {
		charts.Hide()
	}
	inspector.Move(fyne.NewPos(0, y))
	inspector.Resize(fyne.NewSize(width, size.Height-y))
}

func (l *panelLayout) console(list, inspector, charts fyne.CanvasObject, size fyne.Size) {
	const sidebarUnits = 18
	sidebar := max(sidebarUnits*theme.TextSize(), list.MinSize().Width)
	if l.expanded {
		charts.Hide()
		l.switcher.Hide()
		list.Hide()
		inspector.Show()
		inspector.Move(fyne.NewPos(0, 0))
		inspector.Resize(size)
		return
	}
	if size.Width < sidebar+ui.Inset+inspector.MinSize().Width {
		charts.Hide()
		l.single(list, inspector, size)
		return
	}
	l.switcher.Hide()
	list.Show()
	inspector.Show()
	height := size.Height
	chartHeight := charts.MinSize().Height
	const serviceLines = 6
	if l.measured && height-chartHeight-ui.Inset >= list.MinSize().Height+serviceLines*theme.TextSize() {
		height -= chartHeight + ui.Inset
		charts.Move(fyne.NewPos(0, height+ui.Inset))
		charts.Resize(fyne.NewSize(sidebar, chartHeight))
		charts.Show()
	} else {
		charts.Hide()
	}
	list.Move(fyne.NewPos(0, 0))
	list.Resize(fyne.NewSize(sidebar, height))
	inspector.Move(fyne.NewPos(sidebar+ui.Inset, 0))
	inspector.Resize(fyne.NewSize(size.Width-sidebar-ui.Inset, size.Height))
}

func (l *panelLayout) single(left, right fyne.CanvasObject, size fyne.Size) {
	show, hide := left, right
	label, icon := i18n.T("Inspect service"), theme.NavigateNextIcon()
	if l.detail {
		show, hide = right, left
		label, icon = i18n.T("Services"), theme.NavigateBackIcon()
	}
	hide.Hide()
	show.Show()
	b := l.switcher
	if b.Text != label {
		b.SetText(label)
		b.SetIcon(icon)
	}
	b.Show()
	b.Resize(b.MinSize())
	top := b.Size().Height + ui.Gap
	show.Move(fyne.NewPos(0, top))
	show.Resize(fyne.NewSize(size.Width, max(0, size.Height-top)))
}

// Keep the page names available before giving space to the wordmark.
type navLayout struct{}

func (*navLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	size := objects[2].MinSize()
	if objects[1].Visible() {
		size.Width += objects[1].MinSize().Width + ui.Gap
		size.Height = max(size.Height, objects[1].MinSize().Height)
	}
	size.Height = max(size.Height, objects[0].MinSize().Height)
	return size
}

func (*navLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	brand, sections, actions := objects[0], objects[1], objects[2]
	actions.Resize(actions.MinSize())
	actions.Move(fyne.NewPos(size.Width-actions.Size().Width, (size.Height-actions.Size().Height)/2))
	var left float32
	room := actions.Position().X - ui.Gap
	needed := brand.MinSize().Width
	if sections.Visible() {
		needed += sections.MinSize().Width + ui.Margin
	}
	if room >= needed {
		brand.Show()
		brand.Resize(brand.MinSize())
		brand.Move(fyne.NewPos(0, (size.Height-brand.Size().Height)/2))
		left = brand.Size().Width + ui.Margin
	} else {
		brand.Hide()
	}
	if sections.Visible() {
		sections.Resize(sections.MinSize())
		sections.Move(fyne.NewPos(left, (size.Height-sections.Size().Height)/2))
	}
}

type headingLayout struct {
	name  *widget.Label
	extra fyne.CanvasObject
}

func (*headingLayout) MinSize(o []fyne.CanvasObject) fyne.Size {
	minSize := o[0].MinSize().Max(o[1].MinSize())
	minSize.Width += ui.Gap + theme.TextSize()*3
	return minSize
}
func (l *headingLayout) Layout(o []fyne.CanvasObject, size fyne.Size) {
	name, phase := o[0], o[1]
	const maxName = 0.65
	var extra float32
	if l.extra != nil {
		extra = l.extra.MinSize().Width + theme.Padding()
	}
	width := min(
		size.Width*maxName, max(0, size.Width-phase.MinSize().Width-ui.Gap),
		fyne.MeasureText(
			l.name.Text,
			theme.Size(l.name.SizeName),
			fyne.TextStyle{Bold: true},
		).Width+2*theme.InnerPadding()+theme.TextSize()+extra,
	)
	height := name.MinSize().Height
	name.Move(fyne.NewPos(0, (size.Height-height)/2))
	name.Resize(fyne.NewSize(width, height))
	phase.Move(fyne.NewPos(width+ui.Gap, (size.Height-phase.MinSize().Height)/2))
	phase.Resize(fyne.NewSize(max(0, size.Width-width-ui.Gap), phase.MinSize().Height))
}
