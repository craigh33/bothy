//go:build desktop

package library

import (
	"cmp"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	"github.com/craigh33/bothy/internal/desktop/viewmodel/library"
)

func columns() fyne.CanvasObject {
	header := container.New(rowLayout{})
	for _, key := range []string{"Workspace", "Environment", "Runtime", "Cluster", "Last known"} {
		l := ui.Clipped(i18n.T(key))
		l.SizeName = theme.SizeNameCaptionText
		l.Importance = widget.LowImportance
		header.Add(ui.Line(l))
	}
	return container.NewStack(canvas.NewRectangle(ui.Color(theme.ColorNameHeaderBackground)), header)
}

func (v *View) item() (fyne.CanvasObject, func(int)) {
	title, path := ui.Clipped(""), ui.Clipped("")
	title.TextStyle.Bold = true
	path.SizeName = theme.SizeNameCaptionText
	path.Importance = widget.LowImportance
	current := widget.NewLabel(i18n.T("Current"))
	current.SizeName = theme.SizeNameCaptionText
	current.Importance = widget.HighImportance
	badge := canvas.NewRectangle(ui.Color(theme.ColorNameSelection))
	badge.CornerRadius = ui.Tight
	// Labels include the theme's inner padding. Keep the badge on the title baseline.
	trim := float32(ui.Tight) - theme.InnerPadding()
	tag := container.NewStack(badge, container.New(layout.NewCustomPaddedLayout(trim, trim, 0, 0), current))
	name := container.New(nameLayout{title}, title, tag)
	info := container.New(layout.NewCustomPaddedVBoxLayout(-theme.InnerPadding()), name, path)
	folder := widget.NewIcon(ui.Glyph{Symbol: ui.FolderIcon})
	frame := canvas.NewRectangle(ui.Color(theme.ColorNameHeaderBackground))
	frame.CornerRadius = theme.SelectionRadiusSize()
	side := theme.IconInlineSize() + 2*theme.InnerPadding()
	frame.SetMinSize(fyne.NewSquareSize(side))
	identity := container.NewBorder(
		nil,
		nil,
		container.NewCenter(container.NewStack(frame, container.NewCenter(folder))),
		nil,
		info,
	)
	environment, runtime, cluster := ui.Clipped(""), ui.Clipped(""), ui.Clipped("")
	phase := ui.Clipped("")
	icon := widget.NewIcon(theme.RadioButtonIcon())
	state := container.NewBorder(nil, nil, container.NewCenter(icon), nil, ui.Line(phase))
	next := widget.NewIcon(theme.NewColoredResource(theme.NavigateNextIcon(), theme.ColorNamePlaceHolder))
	row := container.New(rowLayout{}, identity, ui.Line(environment), ui.Line(runtime), ui.Line(cluster), state, next)
	return row, func(index int) {
		s := v.rows[index]
		title.SetText(s.Name)
		path.SetText(v.shortPath(s.Path))
		environment.SetText(cmp.Or(s.Environment, i18n.T("default")))
		runtime.SetText(library.Runtime(s.Runtime))
		cluster.SetText(cmp.Or(s.Cluster, "—"))
		var file, env string
		if v.actions.Current != nil {
			file, env = v.actions.Current()
		}
		if file != "" && file == s.Path && env == s.Environment {
			tag.Show()
			frame.FillColor = ui.Color(theme.ColorNameSelection)
			folder.SetResource(ui.Glyph{Symbol: ui.FolderIcon, Tone: theme.ColorNamePrimary})
		} else {
			tag.Hide()
			frame.FillColor = ui.Color(theme.ColorNameHeaderBackground)
			folder.SetResource(ui.Glyph{Symbol: ui.FolderIcon, Tone: theme.ColorNamePlaceHolder})
		}
		frame.Refresh()
		name.Refresh()
		updatePhase(phase, icon, s.Phase)
	}
}

func updatePhase(label *widget.Label, icon *widget.Icon, phase string) {
	text, mark, role := cmp.Or(phase, "Not started"), theme.RadioButtonIcon(), theme.ColorNamePlaceHolder
	label.Importance = widget.LowImportance
	switch phase {
	case "running":
		text, mark, role = "Running", theme.RadioButtonFillIcon(), theme.ColorNameSuccess
		label.Importance = widget.SuccessImportance
	case "watching":
		text, mark, role = "Watching", theme.VisibilityIcon(), theme.ColorNamePrimary
		label.Importance = widget.HighImportance
	case "starting":
		text, mark, role = "Starting", theme.HistoryIcon(), theme.ColorNameWarning
		label.Importance = widget.WarningImportance
	case "failed":
		text, mark, role = "Failed", theme.ErrorIcon(), theme.ColorNameError
		label.Importance = widget.DangerImportance
	case "stopped":
		text = "Stopped"
	}
	label.SetText(i18n.T(text))
	icon.SetResource(theme.NewColoredResource(mark, role))
}

// nameLayout keeps the current marker beside short names and reserves room for it on long ones.
type nameLayout struct{ title *widget.Label }

func (l nameLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return l.title.MinSize()
}

func (l nameLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	tag := objects[1]
	if !tag.Visible() {
		l.title.Resize(size)
		return
	}
	tag.Resize(tag.MinSize())
	textWidth := fyne.MeasureText(l.title.Text, theme.TextSize(), l.title.TextStyle).Width
	width := max(0, min(size.Width-tag.Size().Width, textWidth+2*theme.InnerPadding()+theme.Padding()))
	l.title.Resize(fyne.NewSize(width, size.Height))
	tag.Move(fyne.NewPos(width, (size.Height-tag.Size().Height)/2))
}

// rowLayout uses the same boundaries for the fixed header and the scrolling list.
// Keep the environment visible to distinguish workspaces from the same checkout.
type rowLayout struct{}

func (rowLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	const minWidth = 30
	return fyne.NewSize(theme.TextSize()*minWidth, objects[0].MinSize().Height+ui.Gap)
}

func (rowLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	const (
		name        = 0
		environment = 1
		runtime     = 2
		cluster     = 3
		phase       = 4
		chevron     = 5
		runtimeMin  = 54
		clusterMin  = 70
	)
	content := max(0, size.Width-2*inset-theme.ScrollBarSize()-theme.IconInlineSize())
	const (
		compactShare = .25
		smallShare   = 1.0 / 3
		envShare     = .15
		runtimeShare = .15
		clusterShare = .18
		phaseShare   = .18
	)
	widths := []float32{
		0,
		content * envShare,
		content * runtimeShare,
		content * clusterShare,
		content * phaseShare,
		theme.IconInlineSize(),
	}
	if size.Width < clusterMin*theme.TextSize() {
		widths[cluster] = 0
		widths[phase] = content * compactShare
	}
	if size.Width < runtimeMin*theme.TextSize() {
		widths[runtime] = 0
		widths[environment] = content * compactShare
		widths[phase] = content * smallShare
	}
	widths[name] = content - widths[environment] - widths[runtime] - widths[cluster] - widths[phase]
	x := float32(inset)
	for i, obj := range objects {
		if widths[i] == 0 {
			obj.Hide()
			continue
		}
		obj.Show()
		height := obj.MinSize().Height
		obj.Resize(fyne.NewSize(widths[i], height))
		obj.Move(fyne.NewPos(x, (size.Height-height)/2))
		x += widths[i]
	}
}
