//go:build desktop

package platform

import (
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// Session runs an interactive Bothy command with either a terminal or a streaming log sink.
type Session struct {
	Connect func(*Terminal) error
	Logs    io.Writer
}

// Run owns the helper and its kubectl process until the command exits or its context is cancelled.
func (s Session) Run(cmd *exec.Cmd) error {
	// Both paths put the child in its own process group. A window must never signal the desktop's group.
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	if s.Logs != nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Stdout, cmd.Stderr = s.Logs, s.Logs
		cmd.WaitDelay = time.Second
		return cmd.Run()
	}
	if s.Connect == nil {
		return errors.New("missing terminal connection")
	}
	cmd.Env = append(cmd.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	const initialRows, initialCols = 24, 80
	file, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: initialRows, Cols: initialCols})
	if err != nil {
		return err
	}
	term := &Terminal{File: file}
	err = s.Connect(term)
	if err != nil {
		_ = cmd.Cancel()
	}
	_ = term.Close()
	return errors.Join(err, cmd.Wait())
}

// Terminal synchronizes window resize requests with a closing pseudo-terminal.
type Terminal struct {
	*os.File

	mu sync.Mutex
}

// Resize applies the dimensions reported by the terminal widget.
func (t *Terminal) Resize(rows, cols uint) error {
	if rows == 0 || cols == 0 || rows > math.MaxUint16 || cols > math.MaxUint16 {
		return errors.New("invalid terminal size")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return pty.Setsize(t.File, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
}

// Close disconnects the session.
func (t *Terminal) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.File.Close()
}
