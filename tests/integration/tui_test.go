//go:build integration

package integration

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

type dashboardTerminal struct {
	input  io.Writer
	output *bufio.Reader
}

// Wait for the current screen before sending keys. Terminal writes can split a
// word or include additional screen updates, so consume only through the marker.
func (d dashboardTerminal) wait(t *testing.T, marker string) {
	t.Helper()
	var screen strings.Builder
	for !strings.HasSuffix(screen.String(), marker) {
		b, err := d.output.ReadByte()
		if err != nil {
			t.Fatalf("dashboard ended before displaying %q: %v", marker, err)
		}
		screen.WriteByte(b)
		if strings.HasSuffix(screen.String(), "Workspace action failed") {
			t.Fatalf("dashboard reported an action failure while waiting for %q", marker)
		}
	}
}

func (d dashboardTerminal) press(t *testing.T, keys string) {
	t.Helper()
	if _, err := io.WriteString(d.input, keys); err != nil {
		t.Fatal(err)
	}
}

func (k kindSuite) dashboard(t *testing.T, dir string, timeout time.Duration, run func(dashboardTerminal)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	const launch = `stty rows 32 cols 120 && exec "$BOTHY_TEST_BINARY" ui`
	args := []string{"-qefc", launch, os.DevNull}
	if runtime.GOOS == "darwin" {
		args = []string{"-q", os.DevNull, "/bin/sh", "-c", launch}
	}
	cmd := exec.CommandContext(ctx, "script", args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "BOTHY_TEST_BINARY="+k.binary, "SHELL=/bin/sh", "TERM=xterm-256color")
	cmd.WaitDelay = 2 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	d := dashboardTerminal{input: in, output: bufio.NewReader(out)}
	run(d)
	d.press(t, "q")
	if _, err = io.Copy(io.Discard, d.output); err != nil {
		t.Fatal(err)
	}
	if err = cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}

func (k kindSuite) enableAPIFromDashboard(t *testing.T, dir string) {
	t.Helper()
	k.dashboard(t, dir, 30*time.Second, func(d dashboardTerminal) {
		d.wait(t, "Disabled (1)")
		d.enableAPI(t)
	})
}

func (d dashboardTerminal) enableAPI(t *testing.T) {
	t.Helper()
	d.press(t, "t")
	d.wait(t, "Service switches")
	d.press(t, "k \r")
	d.wait(t, "Saved")
}
