package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/host/store"
)

func TestRun(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "dev")
	c := Client{Home: w.Home, Binary: filepath.Join(w.Home, "missing")}
	p, err := Prepare(w, Restore, map[string]string{nameField: "snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Run(
		t.Context(),
		p,
		RunOptions{},
	); err == nil ||
		!strings.Contains(err.Error(), "confirmation required") {
		t.Fatal(err)
	}
	w.State.Cluster = "another-cluster"
	if err = store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Run(
		t.Context(),
		p,
		RunOptions{Confirmed: true},
	); err == nil ||
		!strings.Contains(err.Error(), "workspace changed") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = c.Run(ctx, p, RunOptions{Confirmed: true}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestLimitedOutput(t *testing.T) {
	var b limitedOutput
	raw := make([]byte, 512<<10)
	for range 2 {
		n, err := b.Write(raw)
		if n != len(raw) || err != nil || !b.truncated || b.buf.Len() != 256<<10 {
			t.Fatal(n, err, b.buf.Len())
		}
	}
}

func TestRunChangedProject(t *testing.T) {
	home := t.TempDir()
	file, other := filepath.Join(home, "bothy.yaml"), filepath.Join(home, "other.yaml")
	if err := os.WriteFile(file, []byte("name: shop\nprojects: {web: {image: nginx}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := Project(home, file, "")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Prepare(w, reset, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(file, other); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(other, file); err != nil {
		t.Fatal(err)
	}
	client := Client{Home: home, Binary: filepath.Join(home, "missing")}
	_, err = client.Run(t.Context(), plan, RunOptions{Confirmed: true})
	if err == nil || !strings.Contains(err.Error(), "workspace path changed") {
		t.Fatal(err)
	}
}

func TestRunInteractive(t *testing.T) {
	w := savedWorkspace(t, t.TempDir(), "dev")
	client := Client{Home: w.Home, Binary: filepath.Join(w.Home, "Bothy Desktop", "bothy")}
	plan, err := Prepare(w, Connect, map[string]string{Service: "postgis"})
	if err != nil {
		t.Fatal(err)
	}
	failed := errors.New("terminal unavailable")
	options := RunOptions{Interactive: func(cmd *exec.Cmd) error {
		args := []string{client.Binary, "db", "-w", w.Owner, "connect", "app", "--service=postgis"}
		if !slices.Equal(cmd.Args, args) || !slices.Contains(cmd.Environ(), "BOTHY_HOME="+w.Home) || cmd.Cancel == nil {
			t.Fatal(cmd.Args)
		}
		return failed
	}}
	if _, err = client.Run(t.Context(), plan, options); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	w.State.Cluster = "other"
	if err = store.Save(w.StatePath, w.State); err != nil {
		t.Fatal(err)
	}
	_, err = client.Run(t.Context(), plan, options)
	if err == nil || !strings.Contains(err.Error(), "workspace changed") {
		t.Fatal(err)
	}
}

func TestRecheckSelection(t *testing.T) {
	w, err := Open(savedWorkspace(t, t.TempDir(), "dev"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Prepare(w, Restore, map[string]string{nameField: "baseline"})
	if err != nil {
		t.Fatal(err)
	}
	if err = plan.recheck(); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(w.File, []byte("name: changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = plan.recheck(); err == nil {
		t.Fatal("accepted a stale restore confirmation")
	}
}
