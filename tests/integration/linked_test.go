//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/workspace/linked"
)

func (k kindSuite) linked(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig")
	t.Setenv("KUBECONFIG", source)
	file := filepath.Join(dir, "team.yaml")
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	// Keep the trusted copy separate from the managed kubeconfig, which up can refresh.
	runKind(t, dir, "kubectl", "--kubeconfig", file, "config", "rename-context", "kind-bothy-local", "team-dev")
	runKind(t, dir, "kubectl", "create", "namespace", "billing")
	runKind(t, dir, "kubectl", "-n", "billing", "create", "deployment", "payments", "--image=nginx:stable-alpine")
	runKind(t, dir, "kubectl", "-n", "billing", "rollout", "status", "deployment/payments", "--timeout=120s")
	identity := []string{"kubectl", "-n", "billing", "get", "deployment/payments",
		"-o", "jsonpath={.metadata.uid}/{.metadata.generation}"}
	before := runKind(t, dir, identity...)
	address := k.teamForward(t, dir)
	k.checkNginx(t, address)
	spec, err := os.ReadFile(filepath.Join(k.root, "examples", "ownership", "bothy.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bothy.yaml"), spec, 0600); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, k.binary, "attach", "payments", "--context", "team-dev", "--kubeconfig", file)
	t.Cleanup(func() { runKind(t, dir, k.binary, "detach", "payments") })
	var health linked.Health
	out := runKind(t, dir, k.binary, "status", "payments", "--metrics", "--json")
	if err := json.Unmarshal([]byte(out), &health); err != nil || health.Ready != 1 ||
		health.Target.Container != "nginx" || health.Status != "Ready" {
		t.Fatal(out, err)
	}
	runKind(t, dir, k.binary, "logs", "payments", "--follow=false")
	runKind(t, dir, k.binary, "events", "payments")
	runKind(t, dir, k.binary, "up", "--runtime", "kind")
	if status := runKind(t, dir, k.binary, "status"); strings.Contains(status, "payments") {
		t.Fatal("ordinary status crossed into linked workloads", status)
	}
	runKind(t, dir, k.binary, "restart", "web")
	runKind(t, dir, k.binary, "down")
	runKind(t, dir, k.binary, "status", "payments")
	runKind(t, dir, k.binary, "detach", "payments")
	if after := runKind(t, dir, identity...); after != before {
		t.Fatalf("team Deployment changed from %q to %q", before, after)
	}
	k.checkNginx(t, address)
}

func (k kindSuite) teamForward(t *testing.T, dir string) string {
	t.Helper()
	log, err := os.CreateTemp(dir, "forward-")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd := exec.CommandContext(t.Context(), "kubectl", "-n", "billing", "port-forward",
		"deployment/payments", ":80", "--address=127.0.0.1")
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	address := regexp.MustCompile(`127\.0\.0\.1:\d+`)
	for range 100 {
		raw, err := os.ReadFile(log.Name())
		if err != nil {
			t.Fatal(err)
		}
		if match := address.Find(raw); match != nil {
			return string(match)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("team port forward did not start")
	return ""
}
