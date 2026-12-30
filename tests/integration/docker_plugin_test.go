//go:build integration

package integration

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/craigh33/bothy/internal/host/command"
)

func TestDockerPlugin(t *testing.T) {
	prefix := t.TempDir()
	plugins := filepath.Join(prefix, "lib", "docker", "cli-plugins")
	bin := filepath.Join(prefix, "bin")
	for _, dir := range []string{bin, plugins} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	docker := filepath.Join(bin, "docker")
	if err := os.WriteFile(docker, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"compose", "buildx"} {
		plugin := filepath.Join(plugins, "docker-"+name)
		cmd := command.DockerPlugin(t.Context(), name, "version")
		if !slices.Equal(cmd.Args, []string{"docker", name, "version"}) {
			t.Fatal(cmd.Args)
		}
		if err := os.WriteFile(plugin, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
		cmd = command.DockerPlugin(t.Context(), name, "version")
		if !slices.Equal(cmd.Args, []string{plugin, "version"}) {
			t.Fatal(cmd.Args)
		}
	}
	if err := os.WriteFile(docker, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := command.DockerPlugin(t.Context(), "compose", "config")
	if !slices.Equal(cmd.Args, []string{"docker", "compose", "config"}) {
		t.Fatal(cmd.Args)
	}
}
