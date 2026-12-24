package project

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/config"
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
	root := filepath.Dir(file)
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
		dockerfile := p.Dockerfile
		if dockerfile == "" {
			dockerfile = "Dockerfile"
		}
		if clone && p.Repo != "" {
			_, err := os.Lstat(dir)
			if errors.Is(err, os.ErrNotExist) {
				if filepath.Dir(dir) != filepath.Dir(root) || strings.HasPrefix(filepath.Base(dir), ".") {
					return fmt.Errorf("%s: clone target must be a visible sibling directory", name)
				}
				u, err := url.Parse(p.Repo)
				https := err == nil && u.Scheme == "https" && u.User == nil
				ssh := err == nil && u.Scheme == "ssh" && u.User != nil && u.User.Username() == "git" &&
					u.User.String() == "git"
				if (!https && !ssh) || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") || u.Path == "" ||
					u.RawQuery != "" ||
					u.Fragment != "" {
					return fmt.Errorf("%s: use an HTTPS or ssh://git@host/path repository URL without credentials", name)
				}
				args := []string{"clone", "--no-recurse-submodules"}
				if p.Ref != "" {
					args = append(args, "--branch", p.Ref)
				}
				args = append(args, "--", p.Repo, dir)
				cmd := exec.Command("git", args...)
				cmd.Env = append(os.Environ(), "GIT_ALLOW_PROTOCOL=https:ssh")
				if err = command.Run(cmd); err != nil {
					return fmt.Errorf("%s: clone failed: %w", name, err)
				}
			} else if err != nil {
				return err
			}
		}
		target := dockerfile
		wantDir := p.CGOMain != "" || p.Ko != nil || p.Custom != nil
		if wantDir {
			target = p.CGOMain
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		status := "missing"
		if info, err := os.Stat(target); err == nil && (wantDir && info.IsDir() || !wantDir && info.Mode().IsRegular()) {
			status = "found"
		}
		fmt.Printf("%-22s %-9s %s\n", name, status, dir)
	}
	return nil
}
