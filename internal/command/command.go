// Package command runs child processes with consistent output and error handling.
package command

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Run streams a command’s output, respecting any writers set by the caller.
func Run(cmd *exec.Cmd) error {
	if cmd.Stdout == nil {
		cmd.Stdout = os.Stdout
	}
	if cmd.Stderr == nil {
		cmd.Stderr = os.Stderr
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	return nil
}

// Output returns trimmed standard output or an error with the command’s diagnostics.
func Output(cmd *exec.Cmd) (string, error) {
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
