//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/skaffold"
)

func TestTeamPreview(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	home := filepath.Join(t.TempDir(), "unused")
	t.Setenv("BOTHY_HOME", home)
	t.Setenv("PATH", t.TempDir())
	const dir = "../../examples/team-skaffold"
	data := runKind(t, dir, bin, "skaffold", "plan", "catalog", "--json")
	var plan skaffold.Plan
	if err := json.Unmarshal(
		[]byte(data),
		&plan,
	); err != nil || plan.Name != "catalog" || len(plan.Hooks) != 1 ||
		len(plan.Dependencies) != 1 {
		t.Fatal(data, err)
	}
	for _, args := range [][]string{
		{"dev", "catalog", "--agent"},
		{"run", "catalog"},
		{"run", "catalog", "--context", "other", "--kubeconfig", "missing", "--allow-hooks"},
		{"run", "catalog", "--context", "kind-bothy-local", "--kubeconfig", "missing"},
		{"plan", "catalog", "-w", "other"},
		{"plan", "missing"},
	} {
		cmd := exec.Command(bin, append([]string{"skaffold"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err == nil || bytes.Contains(out, []byte("executable file")) {
			t.Fatalf("unexpected invocation %v: %s", args, out)
		}
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatal("preview or rejected launch created state")
	}
}

func (k kindSuite) team(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(k.root, "examples/team-skaffold"))); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", shopContext+".kubeconfig")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("KUBECONFIG", file)
	flags := []string{"catalog", "--context", shopContext, "--kubeconfig", file, "--allow-hooks"}
	runKind(t, dir, "kubectl", "--context", shopContext, "create", "namespace", "team-catalog")
	t.Cleanup(func() {
		runKind(t, dir, "kubectl", "--context", shopContext, "delete", "namespace", "team-catalog", "--wait=false")
	})
	runKind(t, dir, append([]string{k.binary, "skaffold", "run"}, flags...)...)
	runKind(
		t,
		dir,
		"kubectl",
		"--context",
		shopContext,
		"-n",
		"team-catalog",
		"rollout",
		"status",
		"deployment/catalog",
		"--timeout=60s",
	)
	runKind(t, dir, append([]string{k.binary, "skaffold", "delete"}, flags...)...)
	empty := func() {
		t.Helper()
		remaining := runKind(
			t,
			dir,
			"kubectl",
			"--context",
			shopContext,
			"-n",
			"team-catalog",
			"get",
			"service/catalog",
			"deployment/catalog",
			"--ignore-not-found",
			"-o",
			"name",
		)
		if strings.TrimSpace(remaining) != "" {
			t.Fatal("team resources survived cleanup", remaining)
		}
	}
	empty()
	t.Run("watch", func(t *testing.T) {
		log, done := k.startWatch(t, dir, append([]string{"skaffold", "dev"}, flags...)...)
		offset := waitForWatch(t, log, done, "Watching for changes", 0)
		k.checkCatalog(t, "Bothy team catalog")
		manifest := filepath.Join(dir, "web.yaml")
		b, err := os.ReadFile(manifest)
		if err != nil {
			t.Fatal(err)
		}
		b = bytes.ReplaceAll(b, []byte("Bothy team catalog"), []byte("Updated team catalog"))
		if err = os.WriteFile(manifest, b, 0600); err != nil {
			t.Fatal(err)
		}
		waitForWatch(t, log, done, "Watching for changes", offset)
		k.checkCatalog(t, "Updated team catalog")
	})
	empty()
}

func (k kindSuite) checkCatalog(t *testing.T, expected string) {
	t.Helper()
	for range 30 {
		resp, err := k.client.Get("http://127.0.0.1:18080/")
		if err == nil {
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr == nil && strings.TrimSpace(string(body)) == expected {
				return
			}
		}
		time.Sleep(time.Second)
	}
	t.Fatal("Skaffold forward did not serve", expected)
}
