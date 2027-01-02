//go:build desktop

package settings

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"

	"github.com/craigh33/bothy/internal/desktop/view/ui"
	model "github.com/craigh33/bothy/internal/desktop/viewmodel/settings"
)

type shade uint32

func (c shade) RGBA() (uint32, uint32, uint32, uint32) {
	const redShift, greenShift, mask, scale = 16, 8, 255, 257
	return uint32(c>>redShift&mask) * scale, uint32(c>>greenShift&mask) * scale, uint32(c&mask) * scale, mask * scale
}

type palette struct {
	columns, output                                    shade
	base, panel, text, dim, divider, border, selection shade
	accent, onAccent, good, warn, bad, info            shade
}

func colors(name string) palette {
	const (
		birch = iota
		heather
		loch
		peat
		count
	)
	col := birch
	switch name {
	case model.Heather:
		col = heather
	case model.Loch:
		col = loch
	case model.Peat:
		col = peat
	}
	type row [count]shade
	return palette{
		// Birch, Heather, Loch and Peat, from left to right.
		columns:   row{0xf3f6f5, 0xf7f5f9, 0x1a2733, 0x3a3130}[col],
		output:    row{0xf9fcfb, 0xf9f6fc, 0x111a23, 0x282424}[col],
		base:      row{0xf3f6f5, 0xf7f5f9, 0x0e151e, 0x221e1f}[col],
		panel:     row{0xffffff, 0xfffdff, 0x151f2a, 0x302a2a}[col],
		text:      row{0x152e32, 0x2e2139, 0xe9f0f3, 0xfcf4ec}[col],
		dim:       row{0x53696c, 0x675b71, 0xa5b8c3, 0xcbbfba}[col],
		divider:   row{0xdce4e3, 0xe6dfeb, 0x31404d, 0x514645}[col],
		border:    row{0x728685, 0x897993, 0x82999a, 0xab9890}[col],
		selection: row{0xe2f2ed, 0xefe7f8, 0x153b3c, 0x543b2b}[col],
		accent:    row{0x067460, 0x774196, 0x73dfc4, 0xffbc87}[col],
		onAccent:  row{0xffffff, 0xffffff, 0x0c2c27, 0x382112}[col],
		good:      row{0x10775b, 0x166b56, 0x70dfb3, 0x97dabb}[col],
		warn:      row{0x985509, 0x945108, 0xffc387, 0xffcd6f}[col],
		bad:       row{0xb03336, 0xad2945, 0xff9285, 0xff9f9f}[col],
		info:      row{0x356ab3, 0x435ab3, 0x8baeff, 0xa7cbff}[col],
	}
}

type desktopTheme struct {
	fyne.Theme
	model.Appearance
}

func (t desktopTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	key := t.Day
	if t.DarkMode(variant == theme.VariantDark) {
		key, variant = t.Night, theme.VariantDark
	} else {
		variant = theme.VariantLight
	}
	p := colors(key)
	switch name {
	case theme.ColorNameBackground, theme.ColorNameHeaderBackground:
		return p.base
	case theme.ColorNameMenuBackground,
		theme.ColorNameOverlayBackground,
		ui.ColorNamePanel:
		return p.panel
	case theme.ColorNameForeground:
		return p.text
	case theme.ColorNameForegroundOnPrimary,
		theme.ColorNameForegroundOnSuccess,
		theme.ColorNameForegroundOnError,
		theme.ColorNameForegroundOnWarning:
		return p.onAccent
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return p.accent
	case theme.ColorNameSuccess:
		return p.good
	case theme.ColorNameWarning:
		return p.warn
	case theme.ColorNameError:
		return p.bad
	case theme.ColorNameButton, theme.ColorNameInputBackground:
		return p.panel
	case theme.ColorNameSelection:
		return p.selection
	case theme.ColorNameDisabledButton, theme.ColorNameSeparator:
		return p.divider
	case theme.ColorNameInputBorder, theme.ColorNameScrollBar:
		return p.border
	case theme.ColorNameFocus:
		focus, _ := color.NRGBAModel.Convert(p.info).(color.NRGBA)
		const opacity = 96
		focus.A = opacity
		return focus
	case theme.ColorNamePlaceHolder, theme.ColorNameDisabled:
		return p.dim
	case ui.ColorNameColumns:
		return p.columns
	case ui.ColorNameOutput:
		return p.output
	case ui.ColorNameInfo:
		return p.info
	}
	return t.Theme.Color(name, variant)
}

func (t desktopTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	if name == theme.IconNameArrowDropDown {
		return ui.Glyph{Symbol: "down"}
	}
	return t.Theme.Icon(name)
}

func (t desktopTheme) Size(name fyne.ThemeSizeName) float32 {
	const radius, padding, gap = ui.Radius, ui.Gap, ui.Tight
	switch name {
	case theme.SizeNameButtonRadius, theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return radius
	case theme.SizeNameInnerPadding:
		return padding
	case theme.SizeNamePadding:
		return gap
	case theme.SizeNameCaptionText,
		theme.SizeNameText,
		theme.SizeNameHeadingText,
		theme.SizeNameSubHeadingText,
		theme.SizeNameInlineIcon:
		return t.Theme.Size(name) * float32(t.Scale) / model.DefaultScale
	case ui.SizeNameTable:
		const tableText = 12
		return tableText * float32(t.Scale) / model.DefaultScale
	case ui.SizeNameCode:
		return float32(t.Code)
	}
	return t.Theme.Size(name)
}
