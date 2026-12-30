//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/command"
)

func (k kindSuite) existing(t *testing.T) {
	const alias = "team-dev"
	dir := t.TempDir()
	source := filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("KUBECONFIG", source)
	file := filepath.Join(t.TempDir(), "team.yaml")
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	config := func(args ...string) {
		runKind(t, dir, append([]string{"kubectl", "--kubeconfig", file, "config"}, args...)...)
	}
	config("rename-context", "kind-bothy-local", alias)
	config("set-cluster", "unused", "--server=https://127.0.0.1:1")
	config("set-context", "unrelated", "--cluster=unused")
	config("use-context", "unrelated")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	runKind(t, dir, k.binary, "init")
	runKind(t, dir, k.binary, "up", "--context", alias, "--kubeconfig", file)
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			if err := os.WriteFile(file, before, 0600); err != nil {
				t.Fatal(err)
			}
			runKind(t, dir, k.binary, "down")
		}
	})
	id, address := k.checkExistingWeb(t, dir)
	ns := "bothy-" + id
	if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, before) {
		t.Fatal("launch changed the external kubeconfig")
	}
	config("set-context", alias, "--cluster=unused")
	cmd := exec.Command(k.binary, "down")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil || !bytes.Contains(out, []byte("now points to another cluster")) {
		t.Fatal("expected a retargeted context error before cleanup")
	}
	if err = os.WriteFile(file, before, 0600); err != nil {
		t.Fatal(err)
	}
	k.checkNginx(t, address)

	runKind(t, dir, "kubectl", "-n", ns, "create", "service", "clusterip", "unrelated", "--tcp=8080:8080")
	t.Cleanup(func() { runKind(t, dir, "kubectl", "-n", ns, "delete", "service/unrelated", "--ignore-not-found") })
	runKind(t, k.root, k.binary, "down", "-w", id)
	stopped = true
	remaining := runKind(t, dir, "kubectl", "-n", ns, "get", "deployment,service", "-o", "name")
	if strings.TrimSpace(remaining) != "service/unrelated" {
		t.Fatalf("unexpected resources after down: %s", remaining)
	}
	for path, want := range map[string][]byte{source: original, file: before} {
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) {
			t.Fatal("kubeconfig changed", path)
		}
	}
}

func (k kindSuite) checkExistingWeb(t *testing.T, dir string) (string, string) {
	t.Helper()
	fields := strings.Fields(runKind(t, dir, k.binary, "ports"))
	if len(fields) != 2 || fields[0] != "web:80" {
		t.Fatalf("unexpected forwards %v", fields)
	}
	id := k.workspaceIDs(t, []string{dir}, []string{fields[1]})[dir]
	ns := "bothy-" + id
	var services []struct {
		Name   string `json:"name"`
		Source string `json:"source"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(
		[]byte(runKind(t, k.root, k.binary, "status", "-w", id, "--json")),
		&services,
	); err != nil {
		t.Fatal(err)
	}
	if len(services) != 1 || services[0].Name != "web" || services[0].Status != "Ready" ||
		services[0].Source != "published" {
		t.Fatalf("unexpected status %v", services)
	}
	const label = `jsonpath={.metadata.labels.bothy\.dev/workspace}`
	if owner := runKind(t, dir, "kubectl", "get", "namespace", ns, "-o", label); owner != id {
		t.Fatal("unexpected namespace owner")
	}
	for _, resource := range []string{"deployment/web", "service/web"} {
		if owner := runKind(t, dir, "kubectl", "-n", ns, "get", resource, "-o", label); owner != id {
			t.Fatalf("unexpected owner for %s", resource)
		}
	}
	return id, fields[1]
}

// TestPinnedContext exercises kubectl's config merge locally. No API server is needed.
func TestPinnedContext(t *testing.T) {
	if _, err := exec.LookPath("kubectl"); err != nil {
		t.Skip("requires kubectl")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "original.yaml")
	t.Setenv("KUBECONFIG", file)
	const original = `apiVersion: v1
kind: Config
current-context: unrelated
contexts:
- name: unrelated
  context: {cluster: unused}
- name: dev/team
  context: {cluster: shared, user: developer}
clusters:
- name: shared
  cluster: {server: "https://127.0.0.1:4321"}
- name: unused
  cluster: {server: "https://127.0.0.1:1234"}
users:
- name: developer
  user: {token: fixture-original}
`
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	target := cluster.Target{
		Commands:   command.Executor{},
		Backend:    cluster.Existing,
		Context:    "dev/team",
		Kubeconfig: file,
		Out:        dir,
		Owner:      "team",
		Namespace:  "bothy-team",
	}
	if err := target.Setup(); err != nil {
		t.Fatal(err)
	}
	if err := target.PinContext(); err != nil {
		t.Fatal(err)
	}
	next := strings.NewReplacer("4321", "5555", "fixture-original", "fixture-refreshed").Replace(original)
	if err := os.WriteFile(file, []byte(next), 0600); err != nil {
		t.Fatal(err)
	}
	const fields = "jsonpath={.current-context} {.clusters[0].cluster.server} {.users[0].user.token}"
	got := runKind(t, dir, "kubectl", "config", "view", "--minify", "--raw", "-o", fields)
	if got != "dev/team https://127.0.0.1:4321 fixture-refreshed" {
		t.Fatal("expected a pinned endpoint with refreshed authentication")
	}
	if err := target.Setup(); err == nil || !strings.Contains(err.Error(), "another cluster") {
		t.Fatalf("changed endpoint: %v", err)
	}
}
