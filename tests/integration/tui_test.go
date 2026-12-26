//go:build integration

package integration

import (
	"context"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Send keys only after the corresponding screen has appeared on the terminal.
// The terminal can split text across writes, even in the middle of a word.
type dashboardKeys struct {
	in     io.Writer
	output strings.Builder
	steps  []struct{ wait, keys string }
}

func (d *dashboardKeys) Write(p []byte) (int, error) {
	if len(d.steps) == 0 {
		return len(p), nil
	}
	n, err := d.output.Write(p)
	if strings.Contains(d.output.String(), d.steps[0].wait) {
		_, err = io.WriteString(d.in, d.steps[0].keys)
		d.output.Reset()
		d.steps = d.steps[1:]
	}
	return n, err
}

func (k kindSuite) enableAPIFromDashboard(t *testing.T, dir string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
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
	driver := &dashboardKeys{
		in: in,
		steps: []struct{ wait, keys string }{
			{"Disabled (1)", "t"},
			{"Service switches", "k \rq"},
		},
	}
	cmd.Stdout = driver
	err = cmd.Run()
	if len(driver.steps) != 0 {
		t.Fatalf("dashboard exited before displaying %q: %v", driver.steps[0].wait, err)
	}
	if err != nil {
		t.Fatal(err)
	}
}
