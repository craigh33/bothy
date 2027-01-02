//go:build desktop

package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestActionAlignment(t *testing.T) {
	test.NewTempApp(t)
	for _, placement := range []widget.ButtonIconPlacement{widget.ButtonIconLeadingText, widget.ButtonIconTrailingText} {
		b := Button("preview", Glyph{Symbol: "down"}, nil)
		b.IconPlacement = placement
		r := test.WidgetRenderer(b)
		for _, height := range []float32{40, 64, 40} {
			b.Resize(fyne.NewSize(160, height))
			b.Refresh()
			b.Refresh()
			var caption, icon fyne.CanvasObject
			for _, obj := range r.Objects() {
				switch obj.(type) {
				case *widget.RichText:
					caption = obj
				case *canvas.Image:
					icon = obj
				}
			}
			if caption == nil || icon == nil {
				t.Fatal("missing caption or icon")
			}
			mid := height / 2
			centre := caption.Position().Y + caption.MinSize().Height/2 + textLift()
			if centre < mid-0.5 || centre > mid+0.5 || icon.Position().Y+icon.Size().Height/2 != mid {
				t.Fatalf(
					"at height %v caption centre %v, icon at %v size %v",
					height,
					centre,
					icon.Position(),
					icon.Size(),
				)
			}
		}
	}
}

func TestLine(t *testing.T) {
	test.NewTempApp(t)
	for _, mono := range []bool{false, true} {
		l := Clipped("127.0.0.1:3000")
		l.TextStyle.Monospace = mono
		row := Line(l)
		for _, height := range []float32{44, 68} {
			row.Resize(fyne.NewSize(180, height))
			y := (height - l.MinSize().Height) / 2
			if !mono {
				y -= textLift()
			}
			if l.Size().Width != 180 || l.Size().Height != l.MinSize().Height || l.Position().Y != y {
				t.Fatalf("line at %v, size %v, expected y=%v", l.Position(), l.Size(), y)
			}
		}
	}
}
