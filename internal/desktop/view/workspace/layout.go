//go:build desktop

package workspace

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

// Library remains accessible through navigation when the rail will not fit.
type railLayout struct{ model *viewmodel.Workspace }

func (l *railLayout) MinSize(objects []fyne.CanvasObject) fyne.Size { return objects[1].MinSize() }

func (l *railLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	rail, main := objects[0], objects[1]
	const panelWidth = 60
	var left float32
	if l.model.Page == viewmodel.WorkspacePage &&
		size.Width >= rail.MinSize().Width+max(main.MinSize().Width, panelWidth*theme.TextSize())+navMargin {
		rail.Show()
		rail.Resize(fyne.NewSize(rail.MinSize().Width, size.Height))
		left = rail.MinSize().Width + navMargin
	} else {
		rail.Hide()
	}
	main.Move(fyne.NewPos(left, 0))
	main.Resize(fyne.NewSize(size.Width-left, size.Height))
}

// panelLayout replaces the split with a single pane and a back button at large type sizes.
type panelLayout struct {
	model    *viewmodel.Workspace
	switcher *widget.Button
	detail   bool
}

func (l *panelLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	minSize := objects[0].MinSize().Max(objects[2].MinSize())
	const visibleRows = 8
	minSize.Height = min(minSize.Height, visibleRows*theme.TextSize())
	minSize.Height += l.switcher.MinSize().Height + gap
	return minSize
}

func (l *panelLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	services, console, inspector := objects[0], objects[1], objects[2]
	left, hidden := services, console
	const serviceWidth, inspectorWidth, consoleWidth = 29, 27, 14
	units := float32(serviceWidth)
	if l.model.Page == viewmodel.ConsolePage {
		left, hidden = console, services
		units = consoleWidth
	}
	hidden.Hide()
	minLeft := max(left.MinSize().Width, units*theme.TextSize())
	minRight := max(inspector.MinSize().Width, inspectorWidth*theme.TextSize())
	if size.Width < minLeft+minRight+sectionPadding {
		l.single(left, inspector, size)
		return
	}
	l.switcher.Hide()
	left.Show()
	inspector.Show()
	width := minLeft
	if left == services {
		const proportion = 0.54
		width = max(minLeft, min(size.Width*proportion, size.Width-minRight-sectionPadding))
	}
	left.Move(fyne.NewPos(0, 0))
	left.Resize(fyne.NewSize(width, size.Height))
	inspector.Move(fyne.NewPos(width+sectionPadding, 0))
	inspector.Resize(fyne.NewSize(size.Width-width-sectionPadding, size.Height))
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
	top := b.Size().Height + gap
	show.Move(fyne.NewPos(0, top))
	show.Resize(fyne.NewSize(size.Width, max(0, size.Height-top)))
}

// Keep the page names available before giving space to the wordmark.
type navLayout struct{}

func (*navLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	size := objects[2].MinSize()
	if objects[1].Visible() {
		size.Width += objects[1].MinSize().Width + gap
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
	room := actions.Position().X - gap
	needed := brand.MinSize().Width
	if sections.Visible() {
		needed += sections.MinSize().Width + gap
	}
	if room >= needed {
		brand.Show()
		brand.Resize(brand.MinSize())
		left = brand.Size().Width + gap
	} else {
		brand.Hide()
	}
	if sections.Visible() {
		sections.Resize(sections.MinSize())
		sections.Move(fyne.NewPos(left+(room-left-sections.Size().Width)/2, (size.Height-sections.Size().Height)/2))
	}
}

// In Console keep log lines beside the resource plots. On smaller screens
// reserve the available width for output before stacking optional charts.
type outputLayout struct{ panel *detailPanel }

func (*outputLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	return objects[0].MinSize().Max(fyne.NewSize(0, theme.TextSize()*3))
}

func (l *outputLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	list, charts := objects[0], objects[1]
	p := l.panel
	const sideWidth, wideWidth = 18, 52
	wide := size.Width > wideWidth*theme.TextSize() && p.console
	if p.graphs.Visible() || p.usage.Visible() {
		if wide {
			p.graphs.Layout = layout.NewVBoxLayout()
		} else {
			p.graphs.Layout = layout.NewGridLayoutWithColumns(2)
		}
		charts.Resize(fyne.NewSize(size.Width, charts.MinSize().Height))
		if wide && size.Height >= charts.MinSize().Height {
			charts.Show()
			width := sideWidth * theme.TextSize()
			charts.Resize(fyne.NewSize(width, charts.MinSize().Height))
			charts.Move(fyne.NewPos(size.Width-width, 0))
			list.Move(fyne.NewPos(0, 0))
			list.Resize(fyne.NewSize(size.Width-width-sectionPadding, size.Height))
			return
		}
		top := charts.MinSize().Height + gap
		if size.Height > top+theme.TextSize()*2 {
			charts.Show()
			charts.Move(fyne.NewPos(0, 0))
			list.Move(fyne.NewPos(0, top))
			list.Resize(fyne.NewSize(size.Width, size.Height-top))
			return
		}
	}
	charts.Hide()
	list.Move(fyne.NewPos(0, 0))
	list.Resize(size)
}
