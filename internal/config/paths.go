package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ProjectFile is the default for new projects. Existing flat files keep their identity.
const ProjectFile = ".bothy/bothy.yaml"

// ProjectDir is the base for application paths, including when the file is under .bothy.
func ProjectDir(file string) string {
	dir := filepath.Dir(file)
	if filepath.Base(dir) == ".bothy" {
		return filepath.Dir(dir)
	}
	return dir
}

// InDirectory locates a single project file without searching above dir.
func InDirectory(dir string) (string, error) {
	var found string
	for _, name := range []string{ProjectFile, "bothy.yaml"} {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("%s must be a regular file", path)
		}
		if found != "" {
			return "", errors.New("both .bothy/bothy.yaml and bothy.yaml exist, select one with -f")
		}
		found = path
	}
	return found, nil
}
