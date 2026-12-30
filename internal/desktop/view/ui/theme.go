//go:build desktop

package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

const (
	ColorNameColumns fyne.ThemeColorName = "bothyColumns"
	ColorNameOutput  fyne.ThemeColorName = "bothyOutput"
	SizeNameTable    fyne.ThemeSizeName  = "bothyTable"
	SizeNameCode     fyne.ThemeSizeName  = "bothyCode"
	ColorNamePanel   fyne.ThemeColorName = "bothyPanel"
	ColorNameInfo    fyne.ThemeColorName = "bothyInfo"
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
