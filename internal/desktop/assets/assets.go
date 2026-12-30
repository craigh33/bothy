// Package assets holds the artwork shared by the desktop and its packaging.
package assets

import _ "embed"

//go:embed Icon.png
var Icon []byte

//go:embed landscape.jpg
var Landscape []byte
