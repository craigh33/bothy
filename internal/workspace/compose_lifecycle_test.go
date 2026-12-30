package workspace

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/compose"
	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/tests/mocks"
)

func TestStartCompose(t *testing.T) {
	t.Setenv("DOCKER_HOST", "")
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	if err := os.WriteFile(file, []byte("name: demo\ncompose: {files: [compose.yaml]}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, "compose.yaml"),
		[]byte("services: {api: {image: nginx}}"),
		0600,
	); err != nil {
		t.Fatal(err)
	}
	w := Workspace{Home: t.TempDir(), File: file}
	lock, err := w.Open("test", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err = w.CheckCheckout(); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	docker := composeRunner{w: &w, id: "first", fail: true}
	w.Commands = &mocks.MockRunner{OutputFunc: docker.output}
	opt := config.Options{File: file}
	if err = w.StartCompose(
		t.Context(),
		cfg,
		opt,
		cluster.Options{},
	); err == nil || w.State.Phase != phaseFailed ||
		strings.Contains(err.Error(), "PRIVATE") {
		t.Fatal(err)
	}
	if err = w.StopCompose(t.Context()); err != nil {
		t.Fatal(err)
	}
	docker.fail = false
	if err = w.StartCompose(t.Context(), cfg, opt, cluster.Options{}); err != nil {
		t.Fatal(err)
	}
	if w.State.Ports["api:80"].Local != 48000 || w.State.Phase != phaseRunning {
		t.Fatal("incorrect ports or phase")
	}
	if data, readErr := os.ReadFile(w.StatePath); readErr != nil || strings.Contains(string(data), "PRIVATE") {
		t.Fatal("saved service environment")
	}
	docker.id = "changed"
	if err = w.StopCompose(t.Context()); err == nil || !docker.running {
		t.Fatal("stopped a different engine")
	}
	docker.id = "first"
	if err = w.StopCompose(t.Context()); err != nil || docker.running {
		t.Fatal(err)
	}
}

type composeRunner struct {
	w             *Workspace
	id            string
	running, fail bool
}

func (r *composeRunner) output(cmd *exec.Cmd) (string, error) {
	a := cmd.Args[1:]
	if slices.Equal(a, []string{"context", "show"}) {
		return "local", nil
	}
	if len(a) < 3 || a[0] != "--context" || a[1] != "local" {
		return "", errors.New("missing context")
	}
	a = a[2:]
	switch a[0] {
	case "context":
		return "unix:///docker.sock", nil
	case "info":
		return r.id, nil
	case "network", "volume":
		return "", nil
	case "compose":
		if slices.Contains(a, "config") {
			return fmt.Sprintf(
				`{"name":%q,"services":{"api":{"image":"nginx","environment":{"TOKEN":"PRIVATE"}}}}`,
				r.w.Namespace,
			), nil
		}
		data, err := io.ReadAll(cmd.Stdin)
		if err != nil || !strings.Contains(string(data), r.w.State.Compose.Owner) {
			return "", errors.New("missing label")
		}
		r.running = true
		if r.fail {
			return "", errors.New("PRIVATE")
		}
	case "container":
		return r.inspect(a)
	default:
		return "", errors.New("unexpected command")
	}
	return "", nil
}

func (r *composeRunner) inspect(args []string) (string, error) {
	switch args[1] {
	case "ls":
		if r.running {
			return "abc", nil
		}
	case "inspect":
		if strings.Contains(args[3], "dev.bothy.instance") {
			return r.w.State.Compose.Owner, nil
		}
		return `{"name":"api","state":"running","health":"healthy","ports":{"80/tcp":[{"HostIp":"127.0.0.1","HostPort":"48000"}]}}`, nil
	case "rm":
		r.running = false
	}
	return "", nil
}

func TestComposeStatus(t *testing.T) {
	w := Workspace{}
	if _, err := w.ComposeStatus(t.Context()); !errors.Is(err, compose.ErrOwnership) {
		t.Fatal(err)
	}
}
