// Package assets holds the artwork shared by the desktop and its packaging.
package assets

import (
	"bytes"
	_ "embed"
	"image"
	"image/jpeg"
	"image/png"
	"sync"
)

//go:embed Icon.png
var Icon []byte

//go:embed landscape.jpg
var landscape []byte

// Decode the embedded artwork only once across dashboard refreshes and theme changes.
var (
	Logo      = sync.OnceValues(func() (image.Image, error) { return png.Decode(bytes.NewReader(Icon)) })
	Landscape = sync.OnceValues(func() (image.Image, error) { return jpeg.Decode(bytes.NewReader(landscape)) })
)
