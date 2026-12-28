//go:build integration

package integration

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestDevSignal(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	w := workspace.Workspace{Home: t.TempDir(), File: filepath.Join(dir, "bothy.yaml")}
	const project = "name: demo\nprojects: {web: {image: nginx, ports: [{port: 80, localPort: 18080}]}}\n"
	if err := os.WriteFile(w.File, []byte(project), 0600); err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{
		"docker":    "exit 0",
		"kustomize": "exit 0",
		"kind":      "echo bothy-local",
		"kubectl": `case "$1" in
  config) echo '{"contexts":[{"name":"kind-bothy-local","context":{"cluster":"kind-bothy-local"}}]}' ;;
  *) echo "$BOTHY_WORKSPACE" ;;
esac`,
		"skaffold": `trap 'echo interrupted; exit 0' INT
echo ready
for i in 1 2 3 4 5; do /bin/sleep 0.2; done
exit 1`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "dev", "--runtime", "kind", "-f", w.File)
	cmd.Env = []string{"PATH=" + dir, "BOTHY_HOME=" + w.Home, "KUBECONFIG=" + filepath.Join(dir, "isolated")}
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var interrupted bool
	lines := bufio.NewScanner(stdout)
	for lines.Scan() {
		switch lines.Text() {
		case "ready":
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Error(err)
			}
		case "interrupted":
			interrupted = true
		}
	}
	if err := cmd.Wait(); err != nil || lines.Err() != nil || !interrupted {
		t.Fatalf("dev exit %v, output %v, interrupted %t", err, lines.Err(), interrupted)
	}
	lock, err := w.Open("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if w.State.Phase != "watch ended" || len(w.State.Ports) != 0 {
		t.Fatal(w.State)
	}
}
