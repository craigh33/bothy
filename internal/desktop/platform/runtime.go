// Package platform locates the desktop app's private helper and host tools.
package platform

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Helper resolves the paired CLI without searching the shell path or the current project.
func Helper(executable string) (string, error) {
	if !filepath.IsAbs(executable) {
		return "", errors.New("expected an absolute desktop executable path")
	}
	dir := filepath.Dir(executable)
	if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
		dir = filepath.Join(filepath.Dir(dir), "Helpers")
	}
	binary := filepath.Join(dir, "bothy")
	info, err := os.Lstat(binary)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "", errors.New("the bundled Bothy helper is not executable")
	}
	return binary, nil
}

// ConfigurePath makes tools installed by Homebrew visible when launched from Finder.
func ConfigurePath() error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	paths := filepath.SplitList(os.Getenv("PATH"))
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if !slices.Contains(paths, dir) {
			paths = append(paths, dir)
		}
	}
	return os.Setenv("PATH", strings.Join(paths, string(os.PathListSeparator)))
}
