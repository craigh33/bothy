package config

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// The review already checked the tree for symlinks and fingerprinted all files
// except Git's metadata. Check direct paths before opening add-on files.
func (c *Config) resolveInputs(root, base string) error {
	for _, secrets := range []map[string]string{c.Secrets, c.AWS.Secrets} {
		for n, path := range secrets {
			secrets[n] = ResolvePath(base, path)
		}
	}

	if root == "" {
		return nil
	}
	paths := slices.Collect(maps.Values(c.Secrets))
	paths = slices.AppendSeq(paths, maps.Values(c.AWS.Secrets))
	for _, addon := range c.Addons {
		paths = append(paths, ResolvePath(base, addon.File), ResolvePath(base, addon.Overlay))
	}
	for _, projects := range []map[string]*Project{c.Projects, c.Jobs} {
		for _, p := range projects {
			if *p.Deploy {
				paths = append(paths, p.inputs()...)
			}
		}
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		if err := reviewedInput(root, path); err != nil {
			return err
		}
	}
	return nil
}

func reviewedInput(root, path string) error {
	rel, err := filepath.Rel(root, path)
	component, _, _ := strings.Cut(rel, "/")
	if err != nil || !filepath.IsLocal(rel) || strings.EqualFold(component, ".git") {
		return errors.New("agent inputs must belong to the reviewed checkout")
	}
	return nil
}

func (p *Project) inputs() []string {
	paths := []string{p.Overlay}
	if *p.Build {
		paths = append(paths, p.Context, ResolvePath(p.Context, p.Dockerfile), ResolvePath(p.Context, p.CGOMain))
		for _, secret := range p.BuildSecrets {
			paths = append(paths, ResolvePath(p.Context, secret["src"]))
		}
	}
	if p.Lambda != nil && p.Lambda.Artifact != nil {
		paths = append(paths, p.Lambda.Artifact.Path)
	}
	if p.Helm != nil {
		if p.Helm.Version == "" {
			paths = append(paths, p.Helm.Chart)
		}
		paths = append(paths, p.Helm.Values...)
	}
	return paths
}
