//go:build integration

package integration

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAttachRequiresAllPlatforms(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "release")
	build := exec.Command("go", "build", "-o", bin, "./tools/release")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	dist := filepath.Join(dir, "dist")
	if err := os.Mkdir(dist, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"release-manifest.json", "checksums.txt", "bothy_darwin_amd64.tar.gz",
		"bothy_darwin_arm64.tar.gz", "bothy_linux_amd64.tar.gz", "bothy_stale.tar.gz",
	} {
		if err := os.WriteFile(filepath.Join(dist, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bin, "attach")
	cmd.Dir = dir
	cmd.Env = []string{"TAG=v1.0.0", "PATH=" + dir}
	if out, err := cmd.CombinedOutput(); err == nil || !bytes.Contains(out, []byte("bothy_linux_arm64.tar.gz")) {
		t.Fatalf("missing platform: %v: %s", err, out)
	}
}
