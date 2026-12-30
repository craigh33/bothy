package project

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
)

// Discover finds service checkouts and optionally clones missing repositories.
func Discover(file string, projects map[string]*config.Project, names []string, clone bool) error {
	if len(names) == 0 {
		names = slices.Sorted(maps.Keys(projects))
	}
	for _, n := range names {
		if projects[n] == nil {
			return fmt.Errorf("unknown service %s", n)
		}
	}
	root := checkout.Root(file)
	for _, name := range names {
		p := projects[name]
		dir := p.Context
		if dir == "" && (p.Image != "" || p.Repo != "") {
			dir = "../" + name
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		dir = filepath.Clean(dir)
		if clone && p.Repo != "" {
			if err := cloneMissing(root, name, dir, p); err != nil {
				return err
			}
		}
		status := "missing"
		if checkoutExists(dir, p) {
			status = "found"
		}
		fmt.Fprintf(os.Stdout, "%-22s %-9s %s\n", name, status, dir)
	}
	return nil
}

func checkoutExists(dir string, p *config.Project) bool {
	target := p.Dockerfile
	wantDir := p.CGOMain != "" || p.Ko != nil || p.Custom != nil
	if wantDir {
		target = p.CGOMain
	} else if target == "" {
		target = "Dockerfile"
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	info, err := os.Stat(target)
	if err != nil {
		return false
	}
	if wantDir {
		return info.IsDir()
	}
	return info.Mode().IsRegular()
}

func cloneMissing(root, name, dir string, p *config.Project) error {
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if filepath.Dir(dir) != filepath.Dir(root) || strings.HasPrefix(filepath.Base(dir), ".") {
		return fmt.Errorf("%s: clone target must be a visible sibling directory", name)
	}
	if !validRepository(p.Repo) {
		return fmt.Errorf("%s: use an HTTPS or ssh://git@host/path repository URL without credentials", name)
	}
	args := []string{"clone", "--no-recurse-submodules"}
	if p.Ref != "" {
		args = append(args, "--branch", p.Ref)
	}
	args = append(args, "--", p.Repo, dir)
	cmd := exec.CommandContext(context.Background(), "git", args...)
	cmd.Env = append(os.Environ(), "GIT_ALLOW_PROTOCOL=https:ssh")
	if err := command.Run(cmd); err != nil {
		return fmt.Errorf("%s: clone failed: %w", name, err)
	}
	return nil
}

func validRepository(repo string) bool {
	u, err := url.Parse(repo)
	if err != nil || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") || u.Path == "" ||
		u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.User == nil
	case "ssh":
		return u.User != nil && u.User.String() == "git"
	default:
		return false
	}
}
