package library

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

const example = `version: 1
workspaces:
  # Keep for the API team.
  services:
    repository: https://example.org/team/shop
    config: dev/bothy.yaml
    environment: default
    profile: full
    services: {web: false}
    sources: {api: local}
`

func TestRead(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "bothy", "library.yaml")
	lib, err := Read("")
	if err != nil || lib.doc.Path() != path {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read created files", err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ old, next string }{
		{"version: 1", "version: 2"}, {"version: 1", "version: 1.3"}, {"web: false", "web: null"}, {"web: false", "web: no"},
		{"api: local", "api: command"}, {"dev/bothy.yaml", "../bothy.yaml"}, {"dev/bothy.yaml", "/home/bothy.yaml"},
		{"example.org", "private@example.org"}, {"team/shop", "team/shop?token=private"}, {"team/shop", "team/shop#private"},
		{"profile: full", "token: private"}, {"profile: full", "profile: full\n    profile: other"},
		{"profile: full", "profile: *unknown"}, {"profile: full", "profile: null"}, {"profile: full", "profile: 42"},
		{"web: false", "web: false, web: true"}, {"api: local", "api: local, ../other: local"}, {"", "---\nprivate\n---\n"},
	} {
		data := []byte(strings.Replace(example, tc.old, tc.next, 1))
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = Read(""); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("accepted or leaked %q: %v", tc.next, err)
		}
	}
}

func TestSave(t *testing.T) {
	dir := t.TempDir()
	path, target := filepath.Join(dir, "library.yaml"), filepath.Join(dir, "shared.yaml")
	if err := os.WriteFile(target, []byte(example), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	lib, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	preset, ok := lib.Lookup("services")
	if !ok || preset.Sources["api"] != "local" {
		t.Fatal(preset)
	}
	stale, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	preset.Profile = "quick"
	if err = lib.Save("quick", preset); err != nil {
		t.Fatal(err)
	}
	if err = stale.Save("other", preset); !errors.Is(err, store.ErrChanged) {
		t.Fatal("overwrote concurrent edit", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || !bytes.Contains(data, []byte("# Keep for the API team.")) {
		t.Fatal(string(data), err)
	}
	if dest, linkErr := os.Readlink(path); linkErr != nil || dest != target {
		t.Fatal(dest, linkErr)
	}
	again, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"services": "full", "quick": "quick"} {
		if got, exists := again.Lookup(name); !exists || got.Profile != want {
			t.Fatal(name, got)
		}
	}
}

func TestCheckSources(t *testing.T) {
	cfg := config.Config{
		Projects: map[string]*config.Project{"api": {Context: "."}, "chart": {Helm: &config.Helm{Chart: "./chart"}}},
	}
	for _, tc := range []struct {
		name, mode string
		valid      bool
	}{
		{"api", "local", true}, {"api", "published", false}, {"chart", "local", false}, {"chart", "published", true}, {"missing", "published", false},
	} {
		c := Choices{Sources: map[string]string{tc.name: tc.mode}}
		if err := c.CheckSources(&cfg); (err == nil) != tc.valid {
			t.Error(tc, err)
		}
	}
}
