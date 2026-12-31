//go:build integration

package integration

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

func (d dashboardTerminal) tool(t *testing.T, command string) {
	t.Helper()
	d.press(t, ":")
	d.wait(t, "Command palette")
	d.press(t, command+"\r")
}

func (d dashboardTerminal) closeResult(t *testing.T) {
	t.Helper()
	d.press(t, "\x1b")
	d.wait(t, "Search")
	d.press(t, "\x1b")
	d.wait(t, "F1 Workspace")
}

func TestDashboardTools(t *testing.T) {
	k := kindSuite{binary: filepath.Join(t.TempDir(), "bothy")}
	runKind(t, "../..", "go", "build", "-o", k.binary, "./cmd")
	home := t.TempDir()
	t.Setenv("BOTHY_HOME", home)
	t.Setenv("KUBECONFIG", filepath.Join(home, "isolated"))
	dir := filepath.Join(t.TempDir(), "shop")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, checkout.DefaultFile)
	k.dashboard(t, dir, 30*time.Second, func(d dashboardTerminal) {
		d.wait(t, "F2 Library")
		d.tool(t, "init")
		d.wait(t, "Enter review")
		d.press(t, "\r")
		d.wait(t, "Write a new .bothy/bothy.yaml")
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatal("project written before confirmation")
		}
		d.press(t, "y")
		d.wait(t, "Created .bothy/bothy.yaml.")
		cfg, err := config.Read(file, false)
		if err != nil || cfg.Name != "shop" || cfg.Projects["web"] == nil {
			t.Fatal("expected the default web project", err)
		}
		d.tool(t, "discover")
		d.wait(t, "Enter run")
		d.press(t, "\r")
		d.wait(t, "Success")
		d.wait(t, "missing")
		d.closeResult(t)

		d.press(t, "t")
		d.wait(t, "Service switches")
		d.tool(t, "providers")
		d.wait(t, "Success")
		d.wait(t, "docker-desktop")
		d.closeResult(t)

		d.tool(t, "open")
		d.wait(t, "Enter run")
		d.press(t, "\tpreview\r")
		d.wait(t, "Not started.")
	})
	path, err := filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range []string{"", "preview"} {
		if _, err := os.Stat(filepath.Join(home, "stacks", workspace.ID(path, env))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDashboardSettings(t *testing.T) {
	k := kindSuite{binary: filepath.Join(t.TempDir(), "bothy")}
	runKind(t, "../..", "go", "build", "-o", k.binary, "./cmd")
	dir := presetCheckout(t, "https://example.org/team/shop")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "bothy", "library.yaml")
	runKind(t, dir, k.binary, "disable", "web")
	k.dashboard(t, dir, 30*time.Second, func(d dashboardTerminal) {
		d.wait(t, "Service switches")
		d.tool(t, "settings export")
		d.wait(t, "Enter review")
		d.press(t, "team\r")
		d.wait(t, "services.web")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("saved before confirmation")
		}
		d.press(t, "y")
		d.wait(t, "Success")
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
		d.closeResult(t)
	})
}
