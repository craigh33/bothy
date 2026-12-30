//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestComposeLifecycle(t *testing.T) {
	if os.Getenv("BOTHY_TEST_COMPOSE") != "1" || os.Getenv("RUNNER_TEMP") == "" {
		t.Skip("requires a disposable Docker runner")
	}
	bin := filepath.Join(os.Getenv("RUNNER_TEMP"), "bothy")
	t.Setenv("BOTHY_HOME", t.TempDir())
	paths := []string{t.TempDir(), t.TempDir()}
	var projects []string
	for _, dir := range paths {
		if err := os.CopyFS(dir, os.DirFS("../../examples/compose")); err != nil {
			t.Fatal(err)
		}
		plan := runKind(t, dir, bin, "plan", "--json")
		var preview workspace.LaunchPlan
		if err := json.Unmarshal(
			[]byte(plan),
			&preview,
		); err != nil || preview.Compose == nil ||
			len(preview.Blockers) > 0 {
			t.Fatal(plan, err)
		}
		projects = append(projects, preview.Compose.Project)
		runKind(t, dir, bin, "up")
		runKind(t, dir, bin, "wait", "--timeout", "60s")
		if out := runKind(
			t,
			dir,
			bin,
			"status",
			"--json",
		); !strings.Contains(out, "Completed") ||
			!strings.Contains(out, "Ready") {
			t.Fatal(out)
		}
	}
	first, second := paths[0], paths[1]
	if projects[0] == projects[1] || runKind(t, first, bin, "ports") == runKind(t, second, bin, "ports") {
		t.Fatal("checkouts collided")
	}
	compose := []string{
		"docker",
		"compose",
		"--project-name",
		projects[0],
		"--file",
		"compose.yaml",
		"--file",
		"compose.dev.yaml",
	}
	runKind(t, first, append(compose, "exec", "-T", "cache", "redis-cli", "SET", "counter", "42")...)
	runKind(t, first, append(compose, "exec", "-T", "cache", "redis-cli", "SAVE")...)
	runKind(t, first, bin, "down")
	runKind(t, second, bin, "wait", "--timeout", "15s")
	runKind(t, first, bin, "up", "--profile", "tools")
	runKind(t, first, bin, "wait", "--timeout", "60s")
	if out := runKind(
		t,
		first,
		append(compose, "exec", "-T", "cache", "redis-cli", "GET", "counter")...); strings.TrimSpace(
		out,
	) != "42" {
		t.Fatal("lost retained volume")
	}
	runKind(t, first, bin, "down")
	compose[3] = projects[1]
	runKind(t, second, append(compose, "up", "--force-recreate", "--detach", "--no-deps", "cache")...)
	stop := exec.Command(bin, "down")
	stop.Dir = second
	if err := stop.Run(); err == nil {
		t.Fatal("stale workspace stopped replacement")
	}
	if out := runKind(t, second, append(compose, "ps", "-q", "cache")...); strings.TrimSpace(out) == "" {
		t.Fatal("replacement missing")
	}
}
