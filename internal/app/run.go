package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/proxy"
)

// RunOptions supplies explicit consent and optional interactive terminal streams.
type RunOptions struct {
	Confirmed      bool
	Input          io.Reader
	Output, Errors io.Writer
	ProxyReady     func(proxy.Info)
	// Interactive runs a validated command with a client-provided terminal in place of the standard streams.
	Interactive func(*exec.Cmd) error
}

// Result contains a bounded transcript or a new workspace to display.
type Result struct {
	Output string
	Opened *workspace.Workspace
}

// Run executes a prepared operation. The client never evaluates user input as shell code.
func (c Client) Run(ctx context.Context, p Plan, options RunOptions) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if p.tool.ID == "" || c.Home == "" || p.target.Home != c.Home {
		return Result{}, errors.New("invalid operation or workspace home")
	}
	if p.tool.Confirm != "" && !options.Confirmed {
		return Result{}, errors.New("confirmation required")
	}
	switch {
	case p.infra != nil:
		return p.applyInfrastructure()
	case p.settings != nil:
		return p.applySettings()
	case p.tool.ID == Proxy:
		return Result{}, proxy.Run(ctx, c.Home, p.port, options.ProxyReady)
	}
	if p.tool.ID == OpenProject {
		w, err := Project(c.Home, p.file, p.environment)
		if err != nil {
			return Result{}, err
		}
		return Result{Opened: &w}, nil
	}
	if !filepath.IsAbs(c.Binary) {
		return Result{}, errors.New("expected an absolute path to the Bothy executable")
	}
	if p.change != nil {
		if err := c.Transition(*p.change); err != nil {
			return Result{}, err
		}
		w, err := Open(p.target)
		if err != nil {
			return Result{}, err
		}
		return Result{Opened: &w}, nil
	}
	if p.target.File != "" && p.tool.ID != Init {
		if err := p.recheck(); err != nil {
			return Result{}, err
		}
	}
	return c.command(ctx, p, options)
}

func (p *Plan) recheck() error {
	w, err := Open(p.target)
	if err != nil {
		return err
	}
	if w.State.Namespace == "" {
		file, err := filepath.EvalSymlinks(w.File)
		if err != nil {
			return err
		}
		if file != w.File {
			return errors.New("workspace path changed, reopen the project")
		}
	}
	before, now := p.target.State, w.State
	if p.tool.Confirm != "" && before.ReviewID != "" && before.ReviewID != now.ReviewID {
		return errors.New("workspace changed, reopen the command palette")
	}
	if before.Namespace != now.Namespace || before.Runtime != now.Runtime || before.Cluster != now.Cluster ||
		before.ClusterID != now.ClusterID || before.Kubeconfig != now.Kubeconfig ||
		before.WatchID != now.WatchID {
		return errors.New("workspace changed, reopen the command palette")
	}
	return nil
}

func (c Client) command(ctx context.Context, p Plan, o RunOptions) (Result, error) {
	// #nosec G204 -- The host supplies the executable at startup. A validated plan supplies separate arguments.
	cmd := exec.CommandContext(ctx, c.Binary, p.args...)
	cmd.Dir = p.initDir
	cmd.Env = append(cmd.Environ(), "BOTHY_HOME="+c.Home)
	if p.tool.Interactive {
		if o.Interactive != nil {
			return Result{}, o.Interactive(cmd)
		}
		if o.Input == nil || o.Output == nil || o.Errors == nil {
			return Result{}, errors.New("terminal streams required")
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = o.Input, o.Output, o.Errors
		err := cmd.Run()
		if p.tool.ID == Follow && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == -1 {
			return Result{}, nil
		}
		return Result{}, err
	}
	var transcript limitedOutput
	cmd.Stdout, cmd.Stderr = &transcript, &transcript
	err := cmd.Run()
	result := Result{Output: strings.TrimSpace(transcript.buf.String())}
	if transcript.truncated {
		result.Output += "\nOutput truncated. Run the command in a terminal for the complete output."
	}
	if err != nil {
		return result, fmt.Errorf("%s: %w", p.tool.Title, err)
	}
	if p.tool.ID == Init {
		w, openErr := Project(c.Home, p.file, "")
		if openErr != nil {
			return result, openErr
		}
		result.Opened = &w
	}
	return result, nil
}

type limitedOutput struct {
	buf       bytes.Buffer
	truncated bool
}

func (b *limitedOutput) Write(data []byte) (int, error) {
	const maxBytes = 256 << 10
	n := min(len(data), maxBytes-b.buf.Len())
	if n < len(data) {
		b.truncated = true
	}
	_, err := b.buf.Write(data[:n])
	return len(data), err
}
