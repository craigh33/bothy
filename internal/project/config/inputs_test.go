package config

import (
	"path/filepath"
	"testing"
)

func TestResolveInputs(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "other")
	enabled := true
	for name, p := range map[string]*Project{
		"context":     {Context: outside},
		"dockerfile":  {Context: root, Dockerfile: "../other"},
		"metadata":    {Context: root, Dockerfile: ".git/config"},
		"buildSecret": {Context: root, BuildSecrets: []map[string]string{{"src": "../other"}}},
		"overlay":     {Overlay: outside},
		"chart":       {Helm: &Helm{Chart: outside}},
		"values":      {Helm: &Helm{Chart: root, Values: []string{outside}}},
	} {
		t.Run(name, func(t *testing.T) {
			p.Deploy, p.Build = &enabled, &enabled
			cfg := Config{Projects: map[string]*Project{"api": p}}
			if err := cfg.resolveInputs(root, root); err == nil {
				t.Fatal("accepted an input outside reviewed files")
			}
		})
	}
	cfg := Config{Addons: map[string]Addon{"db": {File: "../other"}}}
	if err := cfg.resolveInputs(root, root); err == nil {
		t.Fatal("accepted an unreviewed add-on file")
	}
	cfg = Config{Secrets: map[string]string{"token": filepath.Join(root, "token")}}
	if err := cfg.resolveInputs(root, root); err != nil {
		t.Fatal(err)
	}
}
