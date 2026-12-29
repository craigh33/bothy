//go:build desktop

package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
)

const (
	SizeNameCode           fyne.ThemeSizeName  = "bothyCode"
	ColorNamePanel         fyne.ThemeColorName = "bothyPanel"
	ColorNameInfo          fyne.ThemeColorName = "bothyInfo"
	ColorNameRail          fyne.ThemeColorName = "bothyRail"
	ColorNameRailSelection fyne.ThemeColorName = "bothyRailSelection"
	ColorNameRailText      fyne.ThemeColorName = "bothyRailText"
	ColorNameRailAccent    fyne.ThemeColorName = "bothyRailAccent"
)

// Color resolves a canvas primitive's colour again when the theme changes.
type Color fyne.ThemeColorName

func (c Color) RGBA() (uint32, uint32, uint32, uint32) {
	s := fyne.CurrentApp().Settings()
	return s.Theme().Color(fyne.ThemeColorName(c), s.ThemeVariant()).RGBA()
}

// DialogSize scales a dialog with its text while leaving room around the overlay.
func DialogSize(window fyne.Window, width, height float32) fyne.Size {
	ratio := theme.TextSize() / theme.DefaultTheme().Size(theme.SizeNameText)
	size := window.Canvas().Size()
	margin := 2 * theme.Padding()
	return fyne.NewSize(min(width*ratio, max(1, size.Width-margin)), min(height*ratio, max(1, size.Height-margin)))
}

// Rail keeps the workspace navigation dark in both appearance modes.
func Rail(content fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(Color(ColorNameRail))
	return container.NewThemeOverride(container.NewStack(bg, content), railTheme{theme.DefaultTheme()})
}

type railTheme struct{ fyne.Theme }

func (railTheme) Size(name fyne.ThemeSizeName) float32 {
	return fyne.CurrentApp().Settings().Theme().Size(name)
}

func (railTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground, theme.ColorNameForegroundOnPrimary:
		name = ColorNameRail
	case theme.ColorNameButton, theme.ColorNameSelection, theme.ColorNameSeparator:
		name = ColorNameRailSelection
	case theme.ColorNameForeground:
		return color.White
	case theme.ColorNameDisabled, theme.ColorNamePlaceHolder:
		name = ColorNameRailText
	case theme.ColorNamePrimary, theme.ColorNameSuccess, theme.ColorNameHyperlink:
		name = ColorNameRailAccent
	}
	return fyne.CurrentApp().Settings().Theme().Color(name, variant)
}
