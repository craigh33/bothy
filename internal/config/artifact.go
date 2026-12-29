package config

import (
	_ "crypto/sha256" // Register SHA-256 for OCI digest validation.
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/distribution/reference"
)

// ImageArtifact selects one logical image from a Skaffold build result.
type ImageArtifact struct {
	File  string
	Image string
}

type buildResult struct {
	Builds []struct {
		Name string `json:"imageName"`
		Tag  string `json:"tag"`
	} `json:"builds"`
}

// Read each file once so projects in the same launch use the same build.
type buildResults map[string]buildResult

// ErrImage marks configuration errors safe to report in offline previews.
var ErrImage = errors.New("invalid published image")

func (p *Project) resolveImage(base, reviewRoot string, results buildResults) error {
	if !*p.Deploy || *p.Build {
		return nil
	}
	image := p.Image
	if a := p.Artifact; a != nil {
		if image != "" || p.Tag != "" {
			return fmt.Errorf("%w: artifact cannot be combined with image or tag", ErrImage)
		}
		var err error
		image, err = results.lookup(base, reviewRoot, *a)
		if err != nil {
			return err
		}
	} else if !strings.Contains(image, "@") {
		return nil
	}
	if p.Tag != "" {
		return fmt.Errorf("%w: choose a tag or digest", ErrImage)
	}
	ref, err := reference.Parse(image)
	pin, ok := ref.(reference.Canonical)
	if err != nil || !ok {
		return fmt.Errorf("%w: supply a complete image reference with a digest", ErrImage)
	}
	p.Image = pin.Name() + "@" + pin.Digest().String()
	return nil
}

func (results buildResults) lookup(base, reviewRoot string, a ImageArtifact) (string, error) {
	if reviewRoot != "" {
		path := ResolvePath(base, a.File)
		if err := reviewedInput(reviewRoot, path); err != nil {
			return "", err
		}
		if resolved, err := filepath.EvalSymlinks(path); err != nil || resolved != filepath.Clean(path) {
			return "", errors.New("agent artifacts require a reviewed file without symlinks")
		}
	}
	if a.Image == "" || !filepath.IsLocal(a.File) || strings.Contains(a.File, "://") {
		return "", fmt.Errorf("%w: set artifact.image and a relative artifact.file", ErrImage)
	}
	file := filepath.Clean(a.File)
	result, ok := results[file]
	if !ok {
		var err error
		result, err = readBuildResult(base, file)
		if err != nil {
			return "", err
		}
		results[file] = result
	}
	var image string
	found := false
	for _, build := range result.Builds {
		if build.Name != a.Image {
			continue
		}
		if found {
			return "", fmt.Errorf("%w: artifact.image matches multiple builds", ErrImage)
		}
		image, found = build.Tag, true
	}
	if !found {
		return "", fmt.Errorf("%w: no build matches artifact.image", ErrImage)
	}
	return image, nil
}

func readBuildResult(base, file string) (buildResult, error) {
	var result buildResult
	root, err := os.OpenRoot(base)
	if err != nil {
		return result, fmt.Errorf("%w: cannot open config directory", ErrImage)
	}
	defer root.Close()
	info, err := root.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return result, fmt.Errorf("%w: artifact.file must be a regular file under the config directory", ErrImage)
	}
	f, err := root.Open(file)
	if err != nil {
		return result, fmt.Errorf("%w: cannot open artifact.file", ErrImage)
	}
	defer f.Close()
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, &result) != nil {
		return result, fmt.Errorf("%w: expected Skaffold build JSON up to 4 MiB in artifact.file", ErrImage)
	}
	return result, nil
}
