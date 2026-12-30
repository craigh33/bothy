//go:build integration

package integration

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace/approval"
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

func TestAgentDeniesForgedApproval(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	checkout, fakeHome, state := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("BOTHY_HOME", state)
	t.Setenv("HOME", fakeHome)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	const spec = `name: example
projects:
  tool:
    helm:
      chart: oci://registry.example.invalid/team/tool
      version: 1.0.0
      values: [values.yaml]
`
	for file, content := range map[string]string{"bothy.yaml": spec, "values.yaml": "token: sensitive"} {
		if err := os.WriteFile(filepath.Join(checkout, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runKind(t, checkout, "git", "init", "-q")
	runKind(t, checkout, "git", "add", ".")
	runKind(t, checkout, "git", "-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-qm", "fixture")
	tools, log := t.TempDir(), filepath.Join(t.TempDir(), "called")
	t.Setenv("PATH", tools)
	t.Setenv("CALL_LOG", log)
	for _, name := range []string{"KIND_CONFIG", "DOCKER_HOST", "DOCKER_CONTEXT", "CONTAINER_HOST"} {
		t.Setenv(name, "")
	}
	for _, name := range []string{"helm", "kubectl", "kind", "docker", "skaffold", "kustomize"} {
		if err := os.WriteFile(
			filepath.Join(tools, name),
			[]byte("#!/bin/sh\necho tool >> \"$CALL_LOG\"\nexit 1\n"),
			0700,
		); err != nil {
			t.Fatal(err)
		}
	}
	out := runKind(t, checkout, bin, "trust", "status", "--runtime", "kind", "--json")
	var status approval.Review
	if err := json.Unmarshal([]byte(out), &status); err != nil || status.Approved || status.Current.Eligible() != nil {
		t.Fatal("expected an eligible unapproved project", err)
	}
	source := status.Current.Source
	key := fmt.Sprintf("%x.json", sha256.Sum256([]byte(source.Repository+"\x00"+source.Config)))
	record, err := json.Marshal(status.Current)
	if err != nil {
		t.Fatal(err)
	}
	for _, destination := range []string{fakeHome, state} {
		dir := filepath.Join(destination, ".bothy-approvals")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, key), record, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bin, "up", "--agent", "--runtime", "kind")
	cmd.Dir = checkout
	result, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(result), "no local approval") ||
		strings.Contains(string(result), "sensitive") {
		t.Fatalf("expected redacted denial: %v, %s", err, result)
	}
	for _, path := range []string{log, filepath.Join(state, "stacks"), filepath.Join(state, "clusters")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("tool call or state created before approval")
		}
	}
}
