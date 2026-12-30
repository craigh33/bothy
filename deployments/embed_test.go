package deployments

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	home := filepath.Join(t.TempDir(), "with spaces")
	var root string
	var err error
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if root, err = Install(home); err != nil {
			t.Fatal(err)
		}
	}
	dirs, _ := os.ReadDir(home)
	if len(dirs) != 1 {
		t.Fatal(dirs)
	}
	if err := filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if strings.HasSuffix(path, ".py") || strings.HasSuffix(path, ".sh") {
			t.Error(path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"deployments/skaffold.yaml",
		"deployments/assets/zot/config.json",
		"deployments/k8s/base/postgres/kustomization.yaml",
		"deployments/k8s/overlays/local/kind/config.yaml",
		"deployments/k8s/overlays/local/apple/kustomization.yaml",
	} {
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Error(err)
		}
	}
}
