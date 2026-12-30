package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	name := "library.yaml"
	current := filepath.Join(home, ".bothy", name)
	legacy := filepath.Join(home, ".config", "bothy", name)
	if path, err := ConfigPath(name); err != nil || path != current {
		t.Fatal(path, err)
	}
	for _, want := range []string{legacy, current} {
		if err := os.MkdirAll(filepath.Dir(want), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(want, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := ConfigPath(name); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}
