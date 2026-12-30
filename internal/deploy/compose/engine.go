package compose

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/host/command"
)

const loopback = "127.0.0.1"

// Runner executes one Docker CLI request. The engine never forwards Docker diagnostics.
type Runner interface {
	Output(*exec.Cmd) (string, error)
}

type Engine struct {
	Runner  Runner
	Context string
	ID      string
}

// Connect pins the current local Docker context and daemon before touching resources.
func Connect(ctx context.Context, runner Runner) (Engine, error) {
	e := Engine{Runner: runner}
	if os.Getenv("DOCKER_HOST") != "" {
		return e, errors.New("choose a local Docker context without DOCKER_HOST")
	}
	name, err := e.output(ctx, nil, "context", "show")
	if err != nil || !label.MatchString(name) {
		return e, errors.New("cannot identify the current Docker context")
	}
	e.Context = name
	host, err := e.output(ctx, nil, "context", "inspect", name, "--format", "{{.Endpoints.docker.Host}}")
	if err != nil || !strings.HasPrefix(host, "unix:///") {
		return e, errors.New("use a local Unix socket Docker context")
	}
	e.ID, err = e.output(ctx, nil, "info", "--format", "{{.ID}}")
	if err != nil || e.ID == "" {
		return e, errors.New("cannot identify the local Docker engine")
	}
	return e, nil
}

func (e Engine) output(ctx context.Context, input io.Reader, args ...string) (string, error) {
	var cmd *exec.Cmd
	if args[0] == Runtime {
		cmd = command.DockerPlugin(ctx, Runtime, args[1:]...)
	} else {
		cmd = exec.CommandContext(ctx, "docker", args...)
	}
	if e.Context != "" {
		cmd.Args = slices.Insert(cmd.Args, 1, "--context", e.Context)
	}
	cmd.Stdin = input
	cmd.Stderr = io.Discard
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "COMPOSE_") })
	result, err := e.Runner.Output(cmd)
	if err != nil {
		return "", errors.New("local Docker command failed, check the local context and Compose installation")
	}
	return result, nil
}
