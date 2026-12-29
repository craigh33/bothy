package library

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	repositoryPattern = regexp.MustCompile(`^https://[a-z0-9][a-z0-9.-]*(/[a-zA-Z0-9_][a-zA-Z0-9_.-]*){2,}$`)
	errOrigin         = errors.New(
		"settings require one HTTPS or Git SSH origin without embedded credentials, query or fragment",
	)
)

// Identify reads local Git metadata only. Never expand URL rewrites, follow
// include directives, ask a credential helper or contact a remote.
func Identify(file, environment string) (Project, error) {
	const timeout = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	git := func(args ...string) (string, error) {
		// #nosec G204 -- Only the fixed metadata queries below reach system Git.
		cmd := exec.CommandContext(
			ctx,
			"/usr/bin/git",
			append([]string{"--no-pager", "-c", "core.fsmonitor=false"}, args...)...)
		cmd.Dir = filepath.Dir(file)
		cmd.Env = []string{
			"PATH=/usr/bin:/bin",
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_OPTIONAL_LOCKS=0",
			"GIT_NO_LAZY_FETCH=1",
		}
		out, err := cmd.Output()
		return strings.TrimSuffix(string(out), "\n"), err
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil || !filepath.IsAbs(root) {
		return Project{}, errors.New("open a Git checkout to share workspace settings")
	}
	relative, err := filepath.Rel(root, file)
	if err != nil {
		return Project{}, errOrigin
	}
	raw, err := git("config", "--local", "--no-includes", "--get-all", "remote.origin.url")
	if err != nil {
		return Project{}, errOrigin
	}
	origin := strings.TrimSuffix(raw, ".git")
	switch {
	case strings.HasPrefix(origin, "git@"):
		origin = "https://" + strings.Replace(strings.TrimPrefix(origin, "git@"), ":", "/", 1)
	case strings.HasPrefix(origin, "ssh://git@"):
		origin = "https://" + strings.TrimPrefix(origin, "ssh://git@")
	}
	project := Project{Repository: origin, Config: relative, Environment: environment}
	if !project.valid() {
		return Project{}, errOrigin
	}
	return project, nil
}
