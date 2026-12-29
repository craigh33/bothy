//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/workspace"
)

func TestArtifactPlan(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bothy")
	runKind(t, "../..", "go", "build", "-o", bin, "./cmd")
	t.Setenv("BOTHY_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	const dir = "../../examples/artifacts"
	var plan workspace.LaunchPlan
	if err := json.Unmarshal([]byte(runKind(t, dir, bin, "plan", "--json")), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Services) != 2 || plan.Services[0].Source != "local" ||
		!strings.HasPrefix(plan.Services[1].Image, "docker.io/library/busybox@sha256:") {
		t.Fatal(plan.Services)
	}
	for _, cmd := range []string{"plan", "services"} {
		if out := runKind(t, dir, bin, cmd); !strings.Contains(out, plan.Services[1].Image) {
			t.Fatal(out)
		}
	}
}

func (k kindSuite) artifacts(t *testing.T) {
	root := t.TempDir()
	for _, example := range []string{"artifacts", "welcome/api"} {
		if err := os.CopyFS(
			filepath.Join(root, example),
			os.DirFS(filepath.Join(k.root, "examples", example)),
		); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "artifacts")
	t.Cleanup(func() { runKind(t, dir, k.binary, "down") })
	t.Setenv("KUBECONFIG", filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", "kind-bothy-local.kubeconfig"))
	log, done := k.startWatch(t, dir, "dev", "--runtime", "kind", "api")
	offset := waitForWatch(t, log, done, "Watching for changes", 0)
	namespace := k.namespace(t, dir)
	image := func(name string) string {
		return runKind(t, dir, "kubectl", "-n", namespace, "get", "deployment/"+name,
			"-o", "jsonpath={.spec.template.spec.containers[0].image}")
	}
	before, worker := image("api"), image("worker")
	if before == "" || !strings.Contains(worker, "busybox@sha256:") {
		t.Fatal(before, worker)
	}
	file := filepath.Join(root, "welcome/api/main.go")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte("test email"), []byte("rebuilt email"))
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	waitForWatch(t, log, done, "Watching for changes", offset)
	if updated := image("api"); updated == "" || updated == before {
		t.Fatalf("API image did not change from %s", before)
	}
	if got := image("worker"); got != worker {
		t.Fatalf("worker changed from %s to %s", worker, got)
	}
}
