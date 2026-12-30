//go:build desktop

package workspace

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

// serviceSwitch retains the button's keyboard activation and focus handling.
type serviceSwitch struct {
	widget.Button

	track     *canvas.Rectangle
	thumb     *canvas.Circle
	state     *widget.Label
	indicator *fyne.Container
	name      string
}

const (
	trackWidth, trackHeight = 34, 20
	thumbSize, thumbInset   = 14, 3
)

func newSwitch() *serviceSwitch {
	s := &serviceSwitch{
		track: canvas.NewRectangle(ui.Color(theme.ColorNamePrimary)),
		thumb: canvas.NewCircle(ui.Color(ui.ColorNamePanel)),
		state: widget.NewLabel(""),
	}
	s.Importance = widget.LowImportance
	s.ExtendBaseWidget(s)
	s.track.SetMinSize(fyne.NewSize(trackWidth, trackHeight))
	s.track.CornerRadius = trackHeight / 2
	s.thumb.Resize(fyne.NewSquareSize(thumbSize))
	s.indicator = container.NewStack(s.track, container.NewWithoutLayout(s.thumb))
	s.state.SizeName = theme.SizeNameCaptionText
	return s
}

func (s *serviceSwitch) AccessibilityLabel() string { return s.name + " · " + s.state.Text }

func (s *serviceSwitch) CreateRenderer() fyne.WidgetRenderer {
	button := s.Button.CreateRenderer()
	return &switchRenderer{WidgetRenderer: button, label: container.NewHBox(s.state, container.NewCenter(s.indicator))}
}

func (s *serviceSwitch) bind(row viewmodel.Row, toggle func()) {
	s.name = row.Name
	s.OnTapped = toggle
	s.track.FillColor = ui.Color(theme.ColorNameInputBorder)
	s.thumb.Move(fyne.NewPos(thumbInset, thumbInset))
	s.state.SetText(i18n.T("Off"))
	if row.Enabled {
		s.track.FillColor = ui.Color(theme.ColorNamePrimary)
		s.thumb.Move(fyne.NewPos(trackWidth-thumbSize-thumbInset, thumbInset))
		s.state.SetText(i18n.T("On"))
	}
	s.track.Refresh()
}

type switchRenderer struct {
	fyne.WidgetRenderer

	label *fyne.Container
}

func (r *switchRenderer) MinSize() fyne.Size {
	return r.label.MinSize().Max(r.WidgetRenderer.MinSize())
}
func (r *switchRenderer) Objects() []fyne.CanvasObject {
	return append(r.WidgetRenderer.Objects(), r.label)
}
func (r *switchRenderer) Layout(size fyne.Size) {
	r.WidgetRenderer.Layout(size)
	r.label.Resize(size)
}
func (r *switchRenderer) Refresh() { r.WidgetRenderer.Refresh(); r.label.Refresh() }
