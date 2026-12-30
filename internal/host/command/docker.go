package command

import (
	"context"
	"os/exec"
	"path/filepath"
)

// DockerPlugin prefers Docker's configured plugin. Homebrew also links plugin
// executables under its prefix, which Docker may omit from its search path.
func DockerPlugin(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "docker", name)
	cmd.Args = append(cmd.Args, args...)
	if cmd.Err != nil || !filepath.IsAbs(cmd.Path) {
		return cmd
	}

	path := filepath.Join(filepath.Dir(cmd.Path), "..", "lib", "docker", "cli-plugins", "docker-"+name)
	if _, err := exec.LookPath(path); err != nil {
		return cmd
	}
	if exec.CommandContext(ctx, "docker", name, "version").Run() == nil {
		return cmd
	}
	return exec.CommandContext(ctx, path, args...)
}
