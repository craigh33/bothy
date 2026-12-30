package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInDirectory(t *testing.T) {
	dir := t.TempDir()
	if file, err := InDirectory(dir); err != nil || file != "" {
		t.Fatal(file, err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".bothy"), 0700); err != nil {
		t.Fatal(err)
	}
	dot := filepath.Join(dir, ProjectFile)
	if err := os.WriteFile(dot, []byte("projects: {api: {context: ./api}}"), 0600); err != nil {
		t.Fatal(err)
	}
	if file, err := InDirectory(dir); err != nil || file != dot {
		t.Fatal(file, err)
	}
	c, err := Read(dot, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Resolve(Options{File: dot}); err != nil || c.Projects["api"].Context != filepath.Join(dir, "api") {
		t.Fatal(c, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "bothy.yaml"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = InDirectory(dir); err == nil {
		t.Fatal("silently selected a workspace")
	}
}
