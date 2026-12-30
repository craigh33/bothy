//go:build integration

package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func TestOfflinePlan(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	tools, home, dir := t.TempDir(), t.TempDir(), t.TempDir()
	trap := filepath.Join(tools, "invocations")
	t.Setenv("BOTHY_HOME", home)
	t.Setenv("PATH", tools)
	t.Setenv("KUBECONFIG", filepath.Join(home, "unused"))
	t.Setenv("BOTHY_FIXTURE", trap)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range offlineTools() {
		if err = os.Symlink(exe, filepath.Join(tools, tool)); err != nil {
			t.Fatal(err)
		}
	}
	other := workspace.Workspace{File: filepath.Join(t.TempDir(), "bothy.yaml"), Home: home}
	if _, err = other.Open("", "", false); err != nil {
		t.Fatal(err)
	}
	state := workspace.State{
		Path:       other.File,
		Name:       "other",
		Namespace:  other.Namespace,
		Phase:      "running",
		Runtime:    cluster.Existing,
		Cluster:    "team-dev",
		ClusterID:  "private",
		Kubeconfig: filepath.Join(home, "private"),
	}
	if err = store.Save(other.StatePath, state); err != nil {
		t.Fatal(err)
	}
	const spec = `name: shop
projects:
  api:
    context: .
    custom: {buildCommand: project-command}
    env: {TOKEN: private}
  web:
    helm:
      chart: oci://registry.example.com/private/demo
      version: "1.2.3"
`
	if err = os.WriteFile(filepath.Join(dir, "bothy.yaml"), []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	out := runKind(t, dir, bin, "plan", "--json")
	var plan workspace.LaunchPlan
	if err = json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.SchemaVersion != 1 || len(plan.MissingTools) != 0 ||
		!slices.Contains(plan.Permissions, "download Helm charts") {
		t.Fatal(plan)
	}
	report := runKind(t, dir, bin, "plan")
	if !strings.Contains(report, "Offline plan for shop") {
		t.Fatal(report)
	}
	for _, hidden := range []string{"project-command", "private", "team-dev"} {
		if strings.Contains(out+report, hidden) {
			t.Fatalf("offline plan exposed %q", hidden)
		}
	}
	var rows []status.Summary
	inventory := runKind(t, dir, bin, "list", "--offline", "--json")
	if err = json.Unmarshal([]byte(inventory), &rows); err != nil || len(rows) != 1 ||
		rows[0].ID != other.Owner || rows[0].Ready != nil || rows[0].Phase != "running" {
		t.Fatal(inventory, err)
	}
	if entries, readErr := os.ReadDir(filepath.Join(home, "stacks")); readErr != nil || len(entries) != 1 {
		t.Fatal("inspection changed saved workspaces", entries, readErr)
	}
	if _, err = os.Stat(trap); !os.IsNotExist(err) {
		t.Fatal("a tool was invoked during offline inspection")
	}
}

func offlineTools() []string {
	return []string{"docker", "container", "kubectl", "kind", "helm", "skaffold", "kustomize", "project-command", "ps"}
}
