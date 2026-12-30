package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/project/checkout"
)

func TestResolveProjectRoot(t *testing.T) {
	dir := t.TempDir()

	if err := os.Mkdir(filepath.Join(dir, ".bothy"), 0700); err != nil {
		t.Fatal(err)
	}
	dot := filepath.Join(dir, checkout.DefaultFile)
	if err := os.WriteFile(dot, []byte("projects: {api: {context: ./api}}"), 0600); err != nil {
		t.Fatal(err)
	}

	c, err := Read(dot, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Resolve(Options{File: dot}); err != nil || c.Projects["api"].Context != filepath.Join(dir, "api") {
		t.Fatal(c, err)
	}
}
