// Package assets holds the artwork shared by the desktop and its packaging.
package assets

import (
	"bytes"
	_ "embed"
	"image"
	"image/jpeg"
	"image/png"
)

//go:embed Icon.png
var Icon []byte

//go:embed landscape.jpg
var landscape []byte

// Logo decodes the app icon for use as a persistent toolbar image.
func Logo() (image.Image, error) {
	return png.Decode(bytes.NewReader(Icon))
}

// Landscape decodes the text-free Library banner.
func Landscape() (image.Image, error) {
	return jpeg.Decode(bytes.NewReader(landscape))
}
