//go:build desktop && integration

package integration

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/term"

	"github.com/craigh33/bothy/internal/desktop/platform"
)

func TestDesktopSessionTerminal(t *testing.T) {
	if os.Getenv("BOTHY_TEST_SESSION") == "terminal" {
		var line string
		if _, err := fmt.Fscanln(os.Stdin, &line); err != nil {
			t.Fatal(err)
		}
		cols, rows, err := term.GetSize(int(os.Stdin.Fd()))
		if err != nil {
			t.Fatal(err)
		}
		if !term.IsTerminal(int(os.Stdout.Fd())) {
			t.Fatal("stdout is not connected to the PTY")
		}
		fmt.Fprintf(os.Stdout, "%dx%d %s %s\n", cols, rows, os.Getenv("TERM"), line)
		return
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestDesktopSessionTerminal$")
	cmd.Env = append(cmd.Environ(), "BOTHY_TEST_SESSION=terminal")
	var output string
	session := platform.Session{Connect: func(tty *platform.Terminal) error {
		if err := tty.Resize(40, 120); err != nil {
			return err
		}
		if _, err := io.WriteString(tty, "ready\n"); err != nil {
			return err
		}
		data, err := io.ReadAll(tty)
		output = string(data)
		if errors.Is(err, syscall.EIO) {
			return nil // Linux reports EIO when the slave closes.
		}
		return err
	}}
	if err = session.Run(cmd); err != nil || !strings.Contains(output, "120x40 xterm-256color ready") {
		t.Fatal(err, output)
	}
}

func TestDesktopSessionCancel(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const run = "-test.run=^TestDesktopSessionCancel$"
	switch os.Getenv("BOTHY_TEST_SESSION") {
	case "helper":
		// Like the Bothy CLI, wait for a child that owns the same streams.
		child := exec.CommandContext(t.Context(), binary, run)
		child.Env = append(child.Environ(), "BOTHY_TEST_SESSION=child")
		child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}
		return
	case "child":
		fmt.Fprintln(os.Stdout, "connected")
		time.Sleep(15 * time.Second)
		return
	}
	for _, kind := range []string{"logs", "terminal"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, run)
			cmd.Env = append(cmd.Environ(), "BOTHY_TEST_SESSION=helper")
			reader, writer := io.Pipe()
			defer reader.Close()
			defer writer.Close()
			session := platform.Session{Logs: writer}
			if kind == "terminal" {
				session = platform.Session{Connect: func(tty *platform.Terminal) error {
					_, _ = io.Copy(writer, tty)
					return nil
				}}
			}
			done := make(chan error, 1)
			go func() {
				err := session.Run(cmd)
				_ = writer.Close()
				done <- err
			}()
			line, err := bufio.NewReader(reader).ReadString('\n')
			if err != nil || strings.TrimSpace(line) != "connected" {
				t.Fatal(line, err)
			}
			cancel()
			select {
			case err = <-done:
				if err == nil || cmd.ProcessState == nil || cmd.ProcessState.Success() {
					t.Fatal("cancel did not reap the session", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("session did not close")
			}
		})
	}
}
