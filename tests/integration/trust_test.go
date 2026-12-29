//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/approval"
)

func TestTrustWorktrees(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	first, other := t.TempDir(), filepath.Join(t.TempDir(), "linked")
	const spec = `name: shop
projects:
  api:
    context: .
    custom: {buildCommand: ./hook.sh}
    env: {TOKEN: hidden}
`
	for path, value := range map[string]string{"bothy.yaml": spec, "hook.sh": "hidden"} {
		if err := os.WriteFile(filepath.Join(first, path), []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	runKind(t, first, "git", "init", "-q")
	runKind(t, first, "git", "add", ".")
	runKind(t, first, "git", "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "fixture")
	runKind(t, first, "git", "worktree", "add", "--detach", other, "HEAD")
	t.Setenv("PATH", t.TempDir())
	check := func(dir string) approval.Request {
		t.Helper()
		out := runKind(t, dir, bin, "trust", "status", "--runtime", "kind", "--json")
		var status approval.Review
		if err := json.Unmarshal(
			[]byte(out),
			&status,
		); err != nil || status.Approved ||
			strings.Contains(out, "hidden") {
			t.Fatal("unexpected trust report", err)
		}
		return status.Current
	}
	source, linked := check(first), check(other)
	if source.Source != linked.Source || source.Plan.Namespace == linked.Plan.Namespace {
		t.Fatal("matching checkouts should share source but keep separate workspaces")
	}
	if err := os.WriteFile(filepath.Join(other, "hook.sh"), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if changed := check(other); source.Source.Contents == changed.Source.Contents {
		t.Fatal("a changed hook must invalidate approval")
	}
	cmd := exec.Command(bin, "trust", "grant", "--runtime", "kind")
	cmd.Dir = first
	cmd.Stdin = strings.NewReader(source.Source.Contents[:12] + "\n")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "terminal") {
		t.Fatalf("redirected grant should fail: %s, %v", out, err)
	}
}
