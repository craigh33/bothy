//go:build integration

package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (k kindSuite) profiles(t *testing.T) {
	dir := t.TempDir()
	const spec = `name: profiles
profiles: {full: ["*"], frontend: [web]}
projects:
  api: {image: nginx:stable-alpine, connect: [postgres]}
  web: {image: nginx:stable-alpine}
`
	if err := os.WriteFile(filepath.Join(dir, "bothy.yaml"), []byte(spec), 0600); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, k.binary, "up", "--runtime", "kind", "--profile", "full")
	t.Cleanup(func() { runKind(t, dir, k.binary, "down") })
	t.Setenv("KUBECONFIG", filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig"))
	namespace := k.namespace(t, dir)
	psql := []string{"kubectl", "-n", namespace, "exec", "deployment/postgres", "--", "psql", "-U", "postgres", "-Atc"}
	const write = "CREATE TABLE proof (value text); INSERT INTO proof VALUES ('preserved')"
	runKind(t, dir, append(psql, write)...)
	runKind(t, dir, k.binary, "up", "--profile", "frontend")
	for _, name := range []string{"deployment/postgres", "service/postgres", "deployment/api"} {
		out := runKind(t, dir, "kubectl", "-n", namespace, "get", name, "--ignore-not-found", "-o", "name")
		if strings.TrimSpace(out) != "" {
			t.Fatalf("frontend retained %s", out)
		}
	}
	runKind(
		t,
		dir,
		"kubectl",
		"-n",
		namespace,
		"get",
		"pvc/postgres-data",
		"secret/bothy-database",
		"deployment/web",
		"-o",
		"name",
	)
	runKind(t, dir, k.binary, "enable", "api", "-w", "profiles")
	runKind(t, dir, k.binary, "up", "--profile", "frontend")
	runKind(t, dir, "kubectl", "-n", namespace, "get", "deployment/api", "-o", "name")
	psql = append(psql, "SELECT value FROM proof")
	if out := runKind(t, dir, psql...); strings.TrimSpace(out) != "preserved" {
		t.Fatalf("PostgreSQL after enabling api: %s", out)
	}
	if err := os.WriteFile(filepath.Join(dir, "bothy.local.yaml"), []byte("addons: [postgres]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runKind(t, dir, k.binary, "services", "--reset", "api")
	runKind(t, dir, k.binary, "up", "--profile", "frontend")
	out := runKind(t, dir, "kubectl", "-n", namespace, "get", "deployment/api", "--ignore-not-found", "-o", "name")
	if strings.TrimSpace(out) != "" {
		t.Fatalf("reset retained %s", out)
	}
	if out := runKind(t, dir, psql...); strings.TrimSpace(out) != "preserved" {
		t.Fatalf("explicit PostgreSQL in frontend profile: %s", out)
	}
}
