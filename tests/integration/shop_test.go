//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/stack"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

const shopContext = "kind-bothy-local"

func TestShopImages(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "examples/shop/bothy.yaml")
	cfg, err := config.Read(file, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Resolve(config.Options{File: file, Published: true}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := stack.Stack{Target: cluster.Target{Root: root, Out: dir, Dir: dir, Namespace: "shop", Context: shopContext}}
	if err := s.Configure(cfg, false, nil); err != nil {
		t.Fatal(err)
	}
	_, digest, pinned := strings.Cut(cfg.Jobs["migrate"].Image, "@")
	if !pinned || !strings.HasSuffix(cfg.Projects["worker"].Image, "@"+digest) {
		t.Fatal("the migration and worker must use the same digest")
	}
	out := runKind(t, dir, "kubectl", "kustomize", "addons/postgres")
	if !strings.Contains(out, "postgres@"+digest) {
		t.Fatal("the database must use the same digest as its clients")
	}
}

func (k kindSuite) shop(t *testing.T) {
	source := filepath.Join(os.Getenv("BOTHY_HOME"), "clusters", shopContext+".kubeconfig")
	file := filepath.Join(t.TempDir(), "developer.yaml")
	config, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, config, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", file)
	t.Setenv("BOTHY_HOME", t.TempDir())
	runKind(t, k.root, "kubectl", "config", "set-cluster", "unused", "--server=https://127.0.0.1:1")
	runKind(t, k.root, "kubectl", "config", "set-context", "developer", "--cluster=unused")
	runKind(t, k.root, "kubectl", "config", "use-context", "developer")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	first, second := t.TempDir(), t.TempDir()
	for _, dir := range []string{first, second} {
		if err := os.CopyFS(dir, os.DirFS(filepath.Join(k.root, "examples", "shop"))); err != nil {
			t.Fatal(err)
		}
	}
	shopInfrastructure(t, first, k.root, k.binary)
	if err := os.WriteFile(filepath.Join(second, "bothy.local.yaml"), []byte(retryMigration), 0600); err != nil {
		t.Fatal(err)
	}
	flags := []string{"--context", shopContext, "--kubeconfig", file, "--published"}
	left := k.shopPlan(t, first, flags)
	right := k.shopPlan(t, second, flags)
	if left == right {
		t.Fatal("checkouts selected the same namespace")
	}
	t.Cleanup(func() { runKind(t, first, k.binary, "down") })
	runKind(t, first, append([]string{k.binary, "up"}, flags...)...)
	images := shopImages(t, first, left)
	url := k.order(t, first, "boots")
	t.Run("cancel", func(t *testing.T) {
		t.Setenv("BOTHY_HOME", t.TempDir())
		t.Cleanup(func() { runKind(t, second, k.binary, "down") })
		log, done := k.startWatch(t, second, append([]string{"dev", "--watch-config"}, flags...)...)
		waitForWatch(t, log, done, "Watching for changes", 0)
		if got := shopImages(t, second, right); got != images {
			t.Fatalf("images differed between jobs: %s, %s", images, got)
		}
		counts := runKind(t, second, "kubectl", "--context", shopContext, "-n", right, "get", "job/migrate",
			"-o", "jsonpath={.status.failed} {.status.succeeded}")
		if counts != "1 1" {
			t.Fatal("expected one failed attempt and one success", counts)
		}
		k.order(t, second, "coat")
	})
	remaining := runKind(t, second, "kubectl", "--context", shopContext, "-n", right, "get",
		"deployment/api", "deployment/worker", "deployment/postgres", "service/api", "service/postgres",
		"job/migrate", "--ignore-not-found", "-o", "name")
	if strings.TrimSpace(remaining) != "" {
		t.Fatal("cancelled job retained workloads", remaining)
	}
	k.checkOrder(t, url, "boots")
	if after, err := os.ReadFile(file); err != nil || !bytes.Equal(before, after) {
		t.Fatal("developer kubeconfig changed", err)
	}
}

// Keep the checked-in migration as the shell's first argument. The database marker
// survives the failed pod so Kubernetes runs the real migration on its one retry.
const retryMigration = `jobs:
  migrate:
    container:
      command:
        - sh
        - -ec
        - |
          if psql -XAtc "SELECT to_regclass('ci_attempt') IS NULL" | grep -qx t; then
            psql -X -v ON_ERROR_STOP=1 -c 'CREATE TABLE ci_attempt (id integer)'
            exit 1
          fi
          exec sh -ec "$0"
`

func (k kindSuite) shopPlan(t *testing.T, dir string, flags []string) string {
	t.Helper()
	out := runKind(t, dir, append([]string{k.binary, "plan", "--json"}, flags...)...)
	var plan workspace.LaunchPlan
	if err := json.Unmarshal([]byte(out), &plan); err != nil || plan.Namespace == "" ||
		len(plan.Blockers) > 0 || len(plan.Jobs) != 1 || plan.Jobs[0] != "migrate" {
		t.Fatal("unexpected launch plan", out, err)
	}
	return plan.Namespace
}

func shopImages(t *testing.T, dir, namespace string) string {
	t.Helper()
	got := runKind(t, dir, "kubectl", "--context", shopContext, "-n", namespace, "get",
		"deployment/api", "deployment/worker", "deployment/postgres", "job/migrate",
		"-o", "jsonpath={.items[*].spec.template.spec.containers[0].image}")
	if strings.Count(got, "@sha256:") != 4 {
		t.Fatal("expected every workload to be pinned", got)
	}
	count := runKind(t, dir, "kubectl", "--context", shopContext, "-n", namespace, "get", "deployment/worker",
		"-o", "jsonpath={.spec.replicas}")
	if count != "1" {
		t.Fatal("expected a single queue consumer", count)
	}
	return got
}

func (k kindSuite) order(t *testing.T, dir, item string) string {
	t.Helper()
	runKind(t, dir, k.binary, "wait", "--timeout", "90s", "--json")
	var ports map[string]string
	if err := json.Unmarshal([]byte(runKind(t, dir, k.binary, "ports", "--json")), &ports); err != nil {
		t.Fatal(err)
	}
	url := "http://" + ports["api:3000"] + "/orders"
	for _, want := range []int{http.StatusCreated, http.StatusConflict} {
		payload := strings.NewReader(`{"id":"1","item":"` + item + `"}`)
		response, err := k.client.Post(url, "application/json", payload)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("order response %d, want %d", response.StatusCode, want)
		}
	}
	k.checkOrder(t, url, item)
	return url
}

func (k kindSuite) checkOrder(t *testing.T, url, item string) {
	t.Helper()
	for range 15 {
		response, err := k.client.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		var orders []struct {
			ID        string `json:"id"`
			Item      string `json:"item"`
			Processed bool   `json:"processed"`
		}
		err = json.NewDecoder(response.Body).Decode(&orders)
		_ = response.Body.Close()
		if err != nil || len(orders) != 1 || orders[0].Item != item || orders[0].ID != "1" {
			t.Fatal("expected one isolated order", orders, err)
		}
		if orders[0].Processed {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("worker never processed the order")
}
