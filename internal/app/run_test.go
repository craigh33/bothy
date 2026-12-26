package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/store"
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
