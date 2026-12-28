package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHelper(t *testing.T) {
	base := t.TempDir()
	t.Setenv("PATH", base)
	bin := filepath.Join(base, "bothy")
	if err := os.WriteFile(bin, nil, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(base, "bothy-desktop")
	if path, err := Helper(exe); err != nil || path != bin {
		t.Fatal(path, err)
	}
	bundle := filepath.Join(base, "Bothy.app", "Contents")
	exe = filepath.Join(bundle, "MacOS", "bothy-desktop")
	if _, err := Helper(exe); err == nil {
		t.Fatal("used the PATH helper")
	}
	dir := filepath.Join(bundle, "Helpers")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "bothy")
	if err := os.WriteFile(name, nil, 0700); err != nil {
		t.Fatal(err)
	}
	if path, err := Helper(exe); err != nil || path != name {
		t.Fatal(path, err)
	}
	if _, err := Helper("bothy-desktop"); err == nil {
		t.Fatal("accepted a relative executable")
	}
}
