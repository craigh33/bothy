//go:build integration

package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/workspace"
)

func (d dashboardTerminal) action(t *testing.T, key, message string) {
	t.Helper()
	d.press(t, "a")
	d.wait(t, "Workspace actions")
	d.press(t, key+"y")
	d.wait(t, message)
}

func (k kindSuite) dashboardLifecycle(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := workspace.Workspace{Home: os.Getenv("BOTHY_HOME"), File: filepath.Join(dir, "bothy.yaml")}
	const spec = `name: lifecycle
profiles: {site: [web]}
projects:
  api: {deploy: false, image: nginx:stable-alpine, ports: [{port: 80}]}
  web: {image: nginx:stable-alpine}
`
	if err := os.WriteFile(w.File, []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", filepath.Join(w.Home, "clusters", "kind-bothy-local.kubeconfig"))
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, k.binary, "down")
		cmd.Dir = dir
		if err := cmd.Run(); err != nil {
			t.Errorf("cleanup after dashboard failure: %v", err)
		}
	})
	k.dashboard(t, dir, 2*time.Minute, func(d dashboardTerminal) {
		d.wait(t, "Service switches")
		d.press(t, "\r")
		d.action(t, "s", "Workspace started.")
		waitForDashboardState(t, &w, "running", "web")
		d.tool(t, "status")
		d.wait(t, "Success")
		d.wait(t, "deployment.apps/web")
		d.closeResult(t)
		ns := w.Namespace
		uid := []string{"kubectl", "-n", ns, "get", "deployment/web", "-o", "jsonpath={.metadata.uid}"}
		before := runKind(t, dir, uid...)
		d.action(t, "r", "Workspace restarted.")
		waitForDashboardState(t, &w, "running", "web")
		if before == "" || runKind(t, dir, uid...) == before {
			t.Fatal("restart did not replace the web deployment")
		}
		d.action(t, "c", "Config watch enabled.")
		waitForDashboardState(t, &w, "watching", "web")
		runKind(t, dir, "kubectl", "-n", ns, "rollout", "status", "deployment/web", "--timeout=30s")
		absent := runKind(t, dir, "kubectl", "-n", ns, "get", "deployment/api", "--ignore-not-found", "-o", "name")
		if strings.TrimSpace(absent) != "" {
			t.Fatal("api is already running before the switch")
		}
		d.enableAPI(t)
		checkServices(t, dir, k.binary,
			serviceSetting{"api", true, "enabled", "published"},
			serviceSetting{"web", true, "default", "published"},
		)
		waitForDashboardState(t, &w, "watching", "api", "web")
		runKind(t, dir, "kubectl", "-n", ns, "wait", "--for=create", "deployment/api", "--timeout=30s")
		runKind(t, dir, "kubectl", "-n", ns, "rollout", "status", "deployment/api", "--timeout=30s")
		d.action(t, "x", "Workspace stopped.")
		waitForDashboardState(t, &w, "stopped")

		d.tool(t, "up")
		d.wait(t, "Enter review")
		d.press(t, "\x1b[C\r")
		d.wait(t, "y confirm")
		d.press(t, "y")
		d.wait(t, "F1 Workspace")
		waitForDashboardState(t, &w, "running", "api", "web")
		if w.State.Profile != "site" {
			t.Fatal("expected profile from the launch form", w.State.Profile)
		}
		d.action(t, "x", "Workspace stopped.")
		waitForDashboardState(t, &w, "stopped")
	})
	lock, err := w.Open("", w.Namespace, true)
	if err != nil {
		t.Fatalf("watch still owns the launch lock: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	out := runKind(t, dir, "kubectl", "-n", w.Namespace, "get", "deployment,service", "-o", "name")
	if strings.TrimSpace(out) != "" {
		t.Fatalf("workspace stop retained resources: %s", out)
	}
}

func waitForDashboardState(t *testing.T, w *workspace.Workspace, phase string, selected ...string) {
	t.Helper()
	deadline := time.After(40 * time.Second)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := w.Open("", w.Namespace, false); err != nil {
			t.Fatal(err)
		}
		s := w.State
		if s.Phase == phase {
			if phase == "stopped" && !s.CleanupPending && len(s.Ports) == 0 {
				return
			}
			slices.Sort(s.Selected)
			watching := s.WatchConfig && s.WatchID != ""
			if phase != "stopped" && watching == (phase == "watching") && slices.Equal(s.Selected, selected) {
				return
			}
		}
		select {
		case <-deadline:
			t.Fatalf("wanted %s %v, got %s %v (watch %v)", phase, selected, s.Phase, s.Selected, s.WatchConfig)
		case <-tick.C:
		}
	}
}
