// Package command runs child processes with consistent output and error handling.
package command

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Executor streams tool output to the selected terminal.
type Executor struct {
	Stdout, Stderr io.Writer
}

func Run(cmd *exec.Cmd) error {
	return Executor{Stdout: os.Stdout, Stderr: os.Stderr}.Run(cmd)
}

// Run streams a command’s output, respecting any writers set by the caller.
func (e Executor) Run(cmd *exec.Cmd) error {
	return e.RunStarted(cmd, nil)
}

// RunStarted signals a successful process start before waiting for its exit.
func (e Executor) RunStarted(cmd *exec.Cmd, started func()) error {
	if cmd.Stdout == nil {
		cmd.Stdout = e.Stdout
	}
	if cmd.Stderr == nil {
		cmd.Stderr = e.Stderr
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	if started != nil {
		started()
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	return nil
}

func Output(cmd *exec.Cmd) (string, error) {
	return Executor{}.Output(cmd)
}

// Output returns trimmed standard output or an error with the command’s diagnostics.
func (Executor) Output(cmd *exec.Cmd) (string, error) {
	data, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("%s: %w: %s", cmd.Args[0], err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}
