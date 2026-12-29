// Package settings owns the local desktop display preferences.
package settings

import "slices"

const (
	System       = "system"
	Light        = "light"
	Dark         = "dark"
	Birch        = "Birch"
	Heather      = "Heather"
	Loch         = "Loch"
	Peat         = "Peat"
	DefaultScale = 100
	DefaultCode  = 13
)

// Appearance holds stable preference values independent of translated labels.
type Appearance struct {
	Mode     string `yaml:"mode"`
	Day      string `yaml:"lightTheme"`
	Night    string `yaml:"darkTheme"`
	Scale    int    `yaml:"textScale"`
	Code     int    `yaml:"codeSize"`
	Language string `yaml:"language"`
}

func Languages() []string   { return []string{System, "en-GB", "de"} }
func Modes() []string       { return []string{System, Light, Dark} }
func LightThemes() []string { return []string{Birch, Heather} }
func DarkThemes() []string  { return []string{Loch, Peat} }
func Scales() []int         { return []int{90, DefaultScale, 115, 125, 150, 175, 200} }
func CodeSizes() []int      { return []int{12, DefaultCode, 14, 16, 18, 20, 24, 26} }

// Validated falls back independently for unset or obsolete preferences.
func (a Appearance) Validated() Appearance {
	if !slices.Contains(Languages(), a.Language) {
		a.Language = System
	}
	if !slices.Contains(Modes(), a.Mode) {
		a.Mode = System
	}
	if !slices.Contains(LightThemes(), a.Day) {
		a.Day = Birch
	}
	if !slices.Contains(DarkThemes(), a.Night) {
		a.Night = Loch
	}
	if !slices.Contains(Scales(), a.Scale) {
		a.Scale = DefaultScale
	}
	if !slices.Contains(CodeSizes(), a.Code) {
		a.Code = DefaultCode
	}
	return a
}

// DarkMode leaves the light and dark assignments intact when switching modes.
func (a Appearance) DarkMode(systemDark bool) bool {
	return a.Mode == Dark || a.Mode == System && systemDark
}
