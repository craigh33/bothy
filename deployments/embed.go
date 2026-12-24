// Package deployments embeds Bothy's deployment templates and build assets.
package deployments

import (
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// LocalOverlay contains the built-in Kubernetes resources relative to the bundle root.
const LocalOverlay = "deployments/k8s/overlays/local"

//go:embed assets k8s/base k8s/overlays/local skaffold.yaml
var assets embed.FS

// Install returns the root containing the extracted, content-addressed bundle.
func Install(home string) (string, error) {
	h := sha256.New()
	if err := fs.WalkDir(assets, ".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := assets.ReadFile(path)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(h, "%s%x", path, sha256.Sum256(b))
		return nil
	}); err != nil {
		return "", err
	}
	root := filepath.Join(home, fmt.Sprintf("assets-%x", h.Sum(nil)[:10]))
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		return root, err
	}
	dir, err := os.MkdirTemp(home, ".assets-")
	if err != nil {
		return "", err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
		}
	}()
	if err = os.CopyFS(filepath.Join(dir, "deployments"), assets); err != nil {
		return "", err
	}
	if err = os.Rename(dir, root); err != nil {
		if _, e := os.Stat(root); e != nil {
			return "", err
		}
	}
	return root, nil
}
