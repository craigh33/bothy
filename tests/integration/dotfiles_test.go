//go:build integration

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/project/checkout"
)

func TestProjectDotfiles(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	dir := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BOTHY_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_CONFIG_HOME", "")
	runKind(t, dir, "git", "init", "-q")
	runKind(t, dir, "git", "remote", "add", "origin", "https://example.org/team/shop")
	sub := filepath.Join(dir, "api")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "Dockerfile"), []byte("FROM scratch"), 0600); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, bin, "init")
	if _, err := os.Stat(filepath.Join(dir, "bothy.yaml")); !os.IsNotExist(err) {
		t.Fatal("generated a flat configuration")
	}
	override := filepath.Join(dir, ".bothy", "bothy.local.yaml")
	if err := os.WriteFile(override, []byte("projects: {api: {build: false, image: nginx}}"), 0600); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, "git", "check-ignore", override)
	if out := runKind(t, sub, bin, "discover"); !strings.Contains(out, "found") || !strings.Contains(out, sub) {
		t.Fatal(out)
	}
	if out := runKind(t, sub, bin, "services"); !strings.Contains(out, "published") {
		t.Fatal(out)
	}
	project, err := app.Project(home, dir, "")
	if err != nil || !strings.HasSuffix(project.File, checkout.DefaultFile) {
		t.Fatal(project.File, err)
	}
	if err = os.WriteFile(
		filepath.Join(dir, "bothy.yaml"),
		[]byte("projects: {old: {image: nginx}}"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "services")
	cmd.Dir = dir
	if err = cmd.Run(); err == nil {
		t.Fatal("ambiguous workspace")
	}
	if out := runKind(t, dir, bin, "services", "-f", "bothy.yaml"); !strings.Contains(out, "old") {
		t.Fatal(out)
	}
}
