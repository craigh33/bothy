package main

import (
	"os"
	"testing"
)

func TestConfigPathExamples(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("examples", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cgo.yaml", "overlay.yaml", "smoke.yaml", "stack.yaml"} {
		path := "examples/" + name
		for _, old := range []string{path, "./" + path} {
			t.Setenv("DEV_CONFIG", old)
			if got, err := configPath(); err != nil || got != "examples/checkout/"+name {
				t.Errorf("missing %s resolved to %q, %v", old, got, err)
			}
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("DEV_CONFIG", path)
		if got, err := configPath(); err != nil || got != path {
			t.Errorf("existing %s resolved to %q, %v", path, got, err)
		}
	}
}

func TestConfigPathOverrides(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("examples", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("custom.yaml", "examples/smoke.yaml"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"examples/smoke.yaml",
		"examples/custom.yaml",
		"examples/checkout/stack.yaml",
		"other/examples/cgo.yaml",
		"other/../examples/overlay.yaml",
	} {
		t.Setenv("DEV_CONFIG", path)
		if got, err := configPath(); err != nil || got != path {
			t.Errorf("%s resolved to %q, %v", path, got, err)
		}
	}
}
