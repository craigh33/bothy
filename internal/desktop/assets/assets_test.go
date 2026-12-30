package assets

import "testing"

func TestLogo(t *testing.T) {
	logo, err := Logo()
	if err != nil {
		t.Fatal(err)
	}
	if b := logo.Bounds(); b.Dx() != 1024 || b.Dy() != 1024 {
		t.Fatal("missing 512pt retina icon", b)
	}
	if _, _, _, alpha := logo.At(0, 0).RGBA(); alpha != 0 {
		t.Fatal("opaque icon corners")
	}
}

func TestLandscape(t *testing.T) {
	scene, err := Landscape()
	if err != nil {
		t.Fatal(err)
	}
	if b := scene.Bounds(); b.Dx() != 3*b.Dy() {
		t.Fatal("unexpected banner aspect ratio", b)
	}
}
